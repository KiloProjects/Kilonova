package sudoapi

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/Yiling-J/theine-go"
	"github.com/shopspring/decimal"
)

// signalTimeout bounds how long recording a signal may hold up the response it belongs to.
const signalTimeout = time.Second

// TracksActivity reports whether activity data may be recorded for u on pb.
func (s *BaseAPI) TracksActivity(u *kilonova.UserFull, pb *kilonova.Problem) bool {
	return signals.Tracked(flags.SignalsEnabled.Of(s.flagset), u.Brief().IsAuthed(), u != nil && u.ActivityOptOut,
		func() bool { return s.IsProblemEditor(u.Brief(), pb) })
}

// recordSignal runs write for a tracked viewer. A signal must never fail or hold up what
// the user asked for, so errors are logged and the time is bounded; it also outlives the request.
func (s *BaseAPI) recordSignal(ctx context.Context, u *kilonova.UserFull, pb *kilonova.Problem, write func(ctx context.Context) error) {
	if !s.TracksActivity(u, pb) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signalTimeout)
	defer cancel()
	if err := write(ctx); err != nil {
		slog.WarnContext(ctx, "Couldn't record signal", slog.Any("err", err), slog.Int("problemID", pb.ID))
	}
}

// ReportActivity records that u has pb's statement on screen, and had it in focus for seconds
// since the last report.
func (s *BaseAPI) ReportActivity(ctx context.Context, u *kilonova.UserFull, pb *kilonova.Problem, seconds int) {
	s.recordSignal(ctx, u, pb, func(ctx context.Context) error {
		return s.signalRepo.ReportActivity(ctx, s.pgx.Pool(), u.ID, pb.ID, s.focusClock.clamp(u.ID, pb.ID, seconds, time.Now()))
	})
}

func (s *BaseAPI) RecordReveal(ctx context.Context, u *kilonova.UserFull, pb *kilonova.Problem, kind signals.Kind) {
	s.recordSignal(ctx, u, pb, func(ctx context.Context) error {
		return s.signalRepo.RecordReveal(ctx, s.pgx.Pool(), u.ID, pb.ID, kind)
	})
}

// RecordSolutionReveal records that u was served sub's source code, if it is someone else's full solution.
func (s *BaseAPI) RecordSolutionReveal(ctx context.Context, u *kilonova.UserFull, sub *kilonova.Submission, pb *kilonova.Problem) {
	if u != nil && u.ID != sub.UserID && isFullScore(sub.Score) {
		s.RecordReveal(ctx, u, pb, signals.KindSolution)
	}
}

func isFullScore(score decimal.Decimal) bool { return score.Equal(decimal.NewFromInt(100)) }

// focusClock remembers when focused time was last reported for a user and problem, so that
// two tabs count once. It is kept in memory only: "when you last had this problem open" is
// not something the privacy policy lists.
type focusClock struct {
	mu   sync.Mutex
	last *theine.Cache[[2]int, time.Time]
}

func newFocusClock() *focusClock {
	c, err := theine.NewBuilder[[2]int, time.Time](10000).Build()
	if err != nil {
		panic(err) // only for an invalid size
	}
	return &focusClock{last: c}
}

func (c *focusClock) clamp(userID, problemID, seconds int, now time.Time) int {
	if seconds <= 0 {
		return 0 // the first-view report of a second tab must not shorten the first one's next report
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key, sinceLast := [2]int{userID, problemID}, signals.MaxReport
	if last, ok := c.last.Get(key); ok {
		sinceLast = now.Sub(last)
	}
	c.last.SetWithTTL(key, now, 1, 10*time.Minute)
	return signals.ClampFocus(seconds, sinceLast)
}

// CanAnswerDifficulty reports whether u may be asked about pb's difficulty at all. Neither
// feature.signals.enabled nor the user's objection matter: an answer is submitted content.
func (s *BaseAPI) CanAnswerDifficulty(u *kilonova.UserBrief, pb *kilonova.Problem) bool {
	return flags.SignalsVotes.Of(s.flagset) && u.IsAuthed() && !s.IsProblemEditor(u, pb)
}

// DifficultyQuestions is what the difficulty panel asks a user about a problem, with the
// answers they already gave.
type DifficultyQuestions struct {
	ProblemID int
	// Solved users are also asked about outside help and comparisons.
	Solved      bool
	Answer      opt.Option[signals.Vote]
	Comparisons []DifficultyComparison
}

// DifficultyComparison asks how the problem compares with Versus; Answer is None until answered.
type DifficultyComparison struct {
	Versus *kilonova.Problem
	Answer opt.Option[signals.Answer]
	// CanAnswer is false when the user no longer has full score on both problems, for example
	// after a re-evaluation: a stored answer can then only be removed.
	CanAnswer bool
}

// DifficultyQuestions returns nil when u is not to be asked about pb: they need full score or
// a real attempt, and pb must be visible to them outside contests.
func (s *BaseAPI) DifficultyQuestions(ctx context.Context, u *kilonova.UserBrief, pb *kilonova.Problem) (*DifficultyQuestions, error) {
	if !s.CanAnswerDifficulty(u, pb) || !s.IsProblemFullyVisible(u, pb) {
		return nil, nil
	}
	q := &DifficultyQuestions{ProblemID: pb.ID, Solved: isFullScore(s.MaxScore(ctx, u.ID, pb.ID))}
	if !q.Solved {
		attempts, err := s.db.SubmissionCount(ctx, kilonova.SubmissionFilter{
			UserID: &u.ID, ProblemID: &pb.ID, Status: kilonova.StatusFinished, CompileError: new(false),
		}, signals.MinAttempts)
		if err != nil {
			return nil, fmt.Errorf("couldn't count attempts: %w", err)
		}
		if attempts < signals.MinAttempts {
			return nil, nil
		}
	}

	votes, err := s.signalRepo.ProblemVotes(ctx, s.pgx.Pool(), u.ID, pb.ID)
	if err != nil {
		return nil, fmt.Errorf("couldn't get difficulty answers: %w", err)
	}
	answers := make(map[int]opt.Option[signals.Answer])
	var order []int
	if q.Solved {
		target, err := s.signalRepo.ComparisonTarget(ctx, s.pgx.Pool(), u.ID, pb.ID, time.Now().Add(-signals.CompareWindow))
		if err != nil {
			return nil, fmt.Errorf("couldn't get problem to compare with: %w", err)
		}
		target.IfSome(func(id int) { order = append(order, id) })
	}
	for _, vote := range votes {
		versusID, ok := vote.VersusProblemID.Get()
		if !ok {
			q.Answer = opt.Some(vote)
			continue
		}
		order = append(order, versusID)
		answers[versusID] = opt.Some(vote.Answer)
	}
	if len(order) == 0 {
		return q, nil
	}
	// No visibility filter: the user solved these, so they know their names.
	problems, err := s.Problems(ctx, kilonova.ProblemFilter{IDs: order})
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*kilonova.Problem, len(problems))
	for _, p := range problems {
		byID[p.ID] = p
	}
	canAnswer := make(map[int]bool)
	if q.Solved {
		solved, err := s.Problems(ctx, kilonova.ProblemFilter{IDs: order, SolvedBy: &u.ID})
		if err != nil {
			return nil, err
		}
		for _, p := range solved {
			canAnswer[p.ID] = true
		}
	}
	for _, id := range order {
		if byID[id] != nil {
			q.Comparisons = append(q.Comparisons, DifficultyComparison{Versus: byID[id], Answer: answers[id], CanAnswer: canAnswer[id]})
		}
	}
	return q, nil
}

// DifficultyAnswer is what a user chose for one of the difficulty questions.
type DifficultyAnswer struct {
	// Versus is the problem compared with, None for the question about the problem itself.
	Versus opt.Option[int]
	// Answer is None to remove the stored answer.
	Answer opt.Option[signals.Answer]
	// UsedHelp only belongs to the question about the problem itself.
	UsedHelp opt.Option[bool]
}

// AnswerDifficulty stores or removes u's answers about pb, all of them or none. The problems
// it is compared with must have been solved as well. Questions not in answers stay as they are.
func (s *BaseAPI) AnswerDifficulty(ctx context.Context, u *kilonova.UserBrief, pb *kilonova.Problem, answers []DifficultyAnswer) error {
	q, err := s.DifficultyQuestions(ctx, u, pb)
	if err != nil {
		return err
	}
	if q == nil {
		return Statusf(403, "You can't answer questions about this problem")
	}
	for _, a := range answers {
		if id, ok := a.Versus.Get(); ok && a.Answer.IsSome() && (!q.Solved || id == pb.ID || !isFullScore(s.MaxScore(ctx, u.ID, id))) {
			return Statusf(400, "You can only compare two problems that you solved")
		}
	}
	err = s.pgx.ReadWriteExec(ctx, answers, func(ctx context.Context, tx postgres.Writer, answers []DifficultyAnswer) error {
		for _, a := range answers {
			var err error
			if answer, ok := a.Answer.Get(); ok {
				err = s.signalRepo.SetVote(ctx, tx, signals.Vote{UserID: u.ID, ProblemID: pb.ID, VersusProblemID: a.Versus, Answer: answer, UsedHelp: a.UsedHelp})
			} else {
				err = s.signalRepo.DeleteVote(ctx, tx, u.ID, pb.ID, a.Versus)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("couldn't store answers: %w", err)
	}
	return nil
}

// DeleteDifficultyAnswers removes every answer of a user, whether or not questions are enabled.
func (s *BaseAPI) DeleteDifficultyAnswers(ctx context.Context, userID int) error {
	if err := s.signalRepo.DeleteVotes(ctx, s.pgx.Pool(), userID); err != nil {
		return fmt.Errorf("couldn't delete answers: %w", err)
	}
	return nil
}

// SetActivityOptOut stores a user's objection to activity data; turning it on deletes theirs.
func (s *BaseAPI) SetActivityOptOut(ctx context.Context, userID int, on bool) error {
	err := s.pgx.ReadWriteExec(ctx, userID, func(ctx context.Context, tx postgres.Writer, userID int) error {
		return s.signalRepo.SetOptOut(ctx, tx, userID, on)
	})
	if err != nil {
		return fmt.Errorf("couldn't update activity data setting: %w", err)
	}
	s.dropCachedUser(ctx, userID)
	return nil
}

// ExportSignals returns the activity data and difficulty answers of a user, for that user only.
func (s *BaseAPI) ExportSignals(ctx context.Context, userID int) (*signals.Export, error) {
	export, err := s.pgx.ReadOnly(ctx, userID, s.signalRepo.Export)
	if err != nil {
		return nil, fmt.Errorf("couldn't get activity data: %w", err)
	}
	return export, nil
}

// signalsRetentionJob keeps the promise that activity data is not stored for more than 12
// months, so it runs whether or not collection is enabled.
func (s *BaseAPI) signalsRetentionJob(ctx context.Context, interval time.Duration) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := s.FoldExpiredSignals(ctx, time.Now()); err != nil {
			slog.ErrorContext(ctx, "Couldn't process expired activity data", slog.Any("err", err))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// FoldExpiredSignals turns the activity data due at now into per-problem counts.
func (s *BaseAPI) FoldExpiredSignals(ctx context.Context, now time.Time) error {
	return s.signalRepo.Fold(ctx, s.pgx.Pool(), signals.RetentionCutoff(now))
}
