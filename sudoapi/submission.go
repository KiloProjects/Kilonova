package sudoapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/db"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/shopspring/decimal"
)

// Submission stuff

func (s *BaseAPI) MaxScoreSubID(ctx context.Context, uid, pbID int) (int, error) {
	id, err := s.db.MaxScoreSubID(ctx, uid, pbID)
	if err != nil {
		return -1, fmt.Errorf("couldn't get max score ID: %w", err)
	}
	return id, nil
}

func (s *BaseAPI) MaxScore(ctx context.Context, uid, pbID int) decimal.Decimal {
	return s.db.MaxScore(ctx, uid, pbID)
}

func (s *BaseAPI) ContestMaxScore(ctx context.Context, uid, pbID, contestID int, freezeTime *time.Time) decimal.Decimal {
	return s.db.ContestMaxScore(ctx, uid, pbID, contestID, freezeTime)
}

func (s *BaseAPI) fillSubmissions(ctx context.Context, cnt int, subs []*kilonova.Submission, look bool, lookingUser *kilonova.UserBrief, truncatedCnt bool) (*Submissions, error) {
	usersMap := make(map[int]*kilonova.UserBrief)
	problemsMap := make(map[int]*kilonova.Problem)

	userIDs := make([]int, 0, len(subs))
	{
		userIDsMap := make(map[int]bool)
		for _, sub := range subs {
			if _, ok := userIDsMap[sub.UserID]; !ok {
				userIDsMap[sub.UserID] = true
				userIDs = append(userIDs, sub.UserID)
			}
		}
	}
	users, err := s.UsersBrief(ctx, kilonova.UserFilter{
		IDs: userIDs,
	})
	if err != nil {
		slog.WarnContext(ctx, "Error getting users", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get users: %w", err)
	}
	for _, u := range users {
		usersMap[u.ID] = u
	}

	problemIDs := make([]int, 0, len(subs))
	{
		problemIDsMap := make(map[int]bool)
		for _, sub := range subs {
			if _, ok := problemIDsMap[sub.ProblemID]; !ok {
				problemIDsMap[sub.ProblemID] = true
				problemIDs = append(problemIDs, sub.ProblemID)
			}
		}
	}
	problems, err := s.Problems(ctx, kilonova.ProblemFilter{
		IDs:         problemIDs,
		Look:        look,
		LookingUser: lookingUser,
	})
	if err != nil {
		slog.WarnContext(ctx, "Error getting problems", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get problems: %w", err)
	}
	for _, problem := range problems {
		problemsMap[problem.ID] = problem
	}

	for i, sub := range subs {
		if _, ok := usersMap[sub.UserID]; !ok {
			slog.WarnContext(ctx, "Couldn't find user in map", slog.Int("userID", sub.UserID))
			continue
		}

		pb, ok := problemsMap[sub.ProblemID]
		if !ok {
			slog.WarnContext(ctx, "Couldn't find problem in map. Something has gone terribly wrong", slog.Int("problemID", sub.ProblemID))
		}

		if look {
			// if pb is nil, then it will failsafe into old-style visibility
			s.filterSubmission(ctx, subs[i], pb, lookingUser)
		}
	}

	return &Submissions{
		Submissions: subs,
		Count:       cnt,
		Truncated:   truncatedCnt,
		Users:       usersMap,
		Problems:    problemsMap,
	}, nil
}

func (s *BaseAPI) Submissions(ctx context.Context, filter kilonova.SubmissionFilter, look bool, lookingUser *kilonova.UserBrief) (*Submissions, error) {
	if filter.Limit == 0 || filter.Limit > 50 {
		filter.Limit = 50
	}

	if filter.Ordering == "" {
		filter.Ordering = "id"
	}

	if look {
		filter.Look = true
		filter.LookingUser = lookingUser
	}

	maxCnt := flags.LimitedSubCount.Of(s.flagset)
	if filter.ContestID != nil || filter.ProblemID != nil || filter.UserID != nil || filter.Username != nil {
		// Never filter on these, for now.
		maxCnt = -100
	}

	// Run the count concurrently with the listing; both can be slow.
	var cnt int
	var cntErr error
	cntDone := make(chan struct{})
	go func() {
		defer close(cntDone)
		cnt, cntErr = s.db.SubmissionCount(ctx, filter, maxCnt+1)
	}()

	subs, err := s.db.Submissions(ctx, filter)
	<-cntDone
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get submissions", slog.Any("err", err))
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, ErrUnknownError
	}

	if err := cntErr; err != nil {
		slog.WarnContext(ctx, "Couldn't get submission count", slog.Any("err", err))
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, ErrUnknownError
	}

	var truncated bool
	if maxCnt > 0 && cnt > maxCnt {
		cnt--
		truncated = true
	}

	return s.fillSubmissions(ctx, cnt, subs, look, lookingUser, truncated)
}

// Remember to do proper authorization when using this
func (s *BaseAPI) RawSubmission(ctx context.Context, id int) (*kilonova.Submission, error) {
	sub, err := s.db.Submission(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get raw submission", slog.Any("err", err))
		return nil, ErrUnknownError
	}
	if sub == nil {
		return nil, Statusf(404, "Couldn't find submission")
	}
	return sub, nil
}

// Should only ever be used for grader stuff
func (s *BaseAPI) RawSubmissions(ctx context.Context, filter kilonova.SubmissionFilter) ([]*kilonova.Submission, error) {
	subs, err := s.db.Submissions(ctx, filter)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get raw submissions", slog.Any("err", err))
		return nil, ErrUnknownError
	}
	return subs, nil
}

func (s *BaseAPI) RawSubmissionFiles(ctx context.Context, subid int) ([]*kilonova.SubmissionFile, error) {
	files, err := s.db.SubmissionFiles(ctx, subid)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get raw submission files", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get submission files: %w", err)
	}
	return files, nil
}

func (s *BaseAPI) RawSubmissionCode(ctx context.Context, subid int) ([]byte, error) {
	//nolint:staticcheck
	data, err := s.db.SubmissionCode(ctx, subid)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get raw submission code", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get submission code: %w", err)
	}
	return data, nil
}

func (s *BaseAPI) SubmissionCode(ctx context.Context, sub *kilonova.Submission, subProblem *kilonova.Problem, lookingUser *kilonova.UserBrief, isLooking bool) ([]byte, error) {
	if sub == nil || subProblem == nil || sub.ProblemID != subProblem.ID {
		return nil, Statusf(400, "Invalid source code parameters")
	}
	if isLooking && !s.isSubmissionVisible(ctx, sub, subProblem, lookingUser, true) {
		return []byte{}, nil
	}
	//nolint:staticcheck
	data, err := s.db.SubmissionCode(ctx, sub.ID)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get submission code", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get submission code: %w", err)
	}
	return data, nil
}

func (s *BaseAPI) SubmissionFiles(ctx context.Context, sub *kilonova.Submission, subProblem *kilonova.Problem, lookingUser *kilonova.UserBrief, isLooking bool) ([]*kilonova.SubmissionFile, error) {
	if sub == nil || subProblem == nil || sub.ProblemID != subProblem.ID {
		return nil, Statusf(400, "Invalid submission file parameters")
	}
	if isLooking && !s.isSubmissionVisible(ctx, sub, subProblem, lookingUser, true) {
		return []*kilonova.SubmissionFile{}, nil
	}
	files, err := s.RawSubmissionFiles(ctx, sub.ID)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get submission files", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get submission files: %w", err)
	}
	return files, nil
}

type FullSubmission = kilonova.FullSubmission

func (s *BaseAPI) Submission(ctx context.Context, subid int, lookingUser *kilonova.UserBrief) (*FullSubmission, error) {
	return s.getSubmission(ctx, subid, lookingUser, true)
}

// FullSubmission gets the submission regardless of if there is a user watching or not
func (s *BaseAPI) FullSubmission(ctx context.Context, subid int) (*FullSubmission, error) {
	return s.getSubmission(ctx, subid, nil, false)
}

func (s *BaseAPI) getSubmission(ctx context.Context, subid int, lookingUser *kilonova.UserBrief, isLooking bool) (*FullSubmission, error) {
	var sub *kilonova.Submission
	var problem *kilonova.Problem
	if isLooking {
		sub2, err := s.db.SubmissionLookingUser(ctx, subid, lookingUser)
		if err != nil || sub2 == nil {
			return nil, Statusf(404, "Submission not found or user may not have access")
		}

		problem2, err := s.Problem(ctx, sub2.ProblemID)
		if err != nil {
			return nil, err
		}

		if !s.IsProblemVisible(lookingUser, problem2) {
			return nil, Statusf(403, "Submission hidden because problem is not visible.")
		}

		s.filterSubmission(ctx, sub2, problem2, lookingUser)
		sub = sub2
		problem = problem2
	} else {
		sub2, err := s.db.Submission(ctx, subid)
		if err != nil || sub2 == nil {
			return nil, Statusf(404, "Submission not found")
		}

		problem2, err := s.Problem(ctx, sub2.ProblemID)
		if err != nil {
			return nil, err
		}

		sub = sub2
		problem = problem2
	}

	rez := &FullSubmission{Submission: *sub, CodeTrulyVisible: s.subVisibleRegardless(ctx, sub, lookingUser, problem, true)}
	author, err := s.UserBrief(ctx, sub.UserID)
	if err != nil {
		return nil, err
	}
	rez.Author = author

	rez.Problem = problem
	rez.ProblemEditor = s.IsProblemEditor(lookingUser, rez.Problem)

	rez.SubTests, err = s.SubTests(ctx, subid)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get subtests", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't fetch subtests: %w", err)
	}

	rez.SubTasks, err = s.SubmissionSubTasks(ctx, subid)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get subtasks", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't fetch subtasks: %w", err)
	}

	return rez, nil
}

func (s *BaseAPI) UpdateSubmission(ctx context.Context, id int, status kilonova.SubmissionUpdate) error {
	if err := s.db.UpdateSubmission(ctx, id, status); err != nil {
		slog.WarnContext(ctx, "Couldn't update submission", slog.Any("err", err), slog.Int("subID", id))
		return fmt.Errorf("couldn't update submission: %w", err)
	}
	return nil
}

// UpdateWorkingSubmission is UpdateSubmission for the grader's results. It does nothing to a submission
// that was queued again during its evaluation, which would otherwise be marked finished and not run again.
func (s *BaseAPI) UpdateWorkingSubmission(ctx context.Context, id int, upd kilonova.SubmissionUpdate) error {
	if err := s.db.BulkUpdateSubmissions(ctx, kilonova.SubmissionFilter{ID: &id, Status: kilonova.StatusWorking}, upd); err != nil {
		slog.WarnContext(ctx, "Couldn't update submission", slog.Any("err", err), slog.Int("subID", id))
		return fmt.Errorf("couldn't update submission: %w", err)
	}
	return nil
}

// RemainingSubmissionCount calculates how many more submissions a user can send
// The first return value shows how many submissions they can still send
// The second return value shows whether there is a limit or not
func (s *BaseAPI) RemainingSubmissionCount(ctx context.Context, contest *kilonova.Contest, problemID int, userID int) (int, bool, error) {
	if contest.MaxSubs < 0 {
		return 1, false, nil
	}
	cnt, err := s.db.SubmissionCount(ctx, kilonova.SubmissionFilter{
		ContestID: &contest.ID,
		ProblemID: &problemID,
		UserID:    &userID,
	}, -1)
	if err != nil {
		return -1, true, fmt.Errorf("couldn't get submission count: %w", err)
	}
	return contest.MaxSubs - cnt, true, nil
}

func (s *BaseAPI) LastSubmissionTime(ctx context.Context, filter kilonova.SubmissionFilter) (*time.Time, error) {
	t, err := s.db.LastSubmissionTime(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("couldn't get last submission time: %w", err)
	}
	return t, nil
}

// sourceSizeLimit is how long a user's source code can be, given the limit for most languages.
func (s *BaseAPI) sourceSizeLimit(author *kilonova.UserBrief, limit int, lang language.Lang) int {
	if slices.ContainsFunc(flags.SourceSizeWhitelist.Of(s.flagset), func(name string) bool { return strings.EqualFold(name, author.Name) }) {
		return math.MaxInt
	}
	if lang.InternalName() == "lean" {
		limit *= 10
	}
	return limit
}

// CreateSubmission produces a new submission and also creates the necessary subtests
func (s *BaseAPI) CreateSubmission(ctx context.Context, author *kilonova.UserFull, problem *kilonova.Problem, code []byte, codeFilename string, lang language.Lang, contestID *int, bypassSubCount bool, extraCode []byte, extraCodeFilename string) (int, error) {
	if author == nil {
		return -1, Statusf(400, "Invalid submission author")
	}
	if problem == nil {
		return -1, Statusf(400, "Invalid submission problem")
	}
	if limit := s.sourceSizeLimit(author.Brief(), problem.SourceSize, lang); len(code) > limit { // Maximum admitted by problem
		return -1, Statusf(400, "Code exceeds %d characters", limit)
	}
	if !s.IsProblemVisible(author.Brief(), problem) {
		return -1, Statusf(400, "Submitter can't see the problem!")
	}

	if !bypassSubCount {
		// Get the number of waiting submissions
		cnt, err := s.db.SubmissionCount(ctx, kilonova.SubmissionFilter{
			UserID:  &author.ID,
			Waiting: true,
		}, -1)
		if err != nil {
			return -1, fmt.Errorf("couldn't get unfinished submission count")
		}

		if flags.WaitingSubLimit.Of(s.flagset) > 0 && cnt >= flags.WaitingSubLimit.Of(s.flagset) {
			return -1, Statusf(400, "You cannot have more than %d submissions to the evaluation queue at once", flags.WaitingSubLimit.Of(s.flagset))
		}

		cnt, err = s.db.SubmissionCount(ctx, kilonova.SubmissionFilter{
			UserID: &author.ID,
			Since:  new(time.Now().Add(-1 * time.Minute)),
		}, -1)
		if err != nil {
			return -1, fmt.Errorf("couldn't get recent submission count")
		}

		if flags.TotalSubLimit.Of(s.flagset) > 0 && cnt > flags.TotalSubLimit.Of(s.flagset) {
			s.LogToDiscord(ctx, "User tried to exceed submission send limit, something might be fishy")
			return -1, Statusf(401, "You cannot submit more than %d submissions in a minute, please wait a bit", flags.TotalSubLimit.Of(s.flagset))
		}

		if !author.VerifiedEmail && flags.UnverifiedSubLimit.Of(s.flagset) > 0 && cnt > flags.UnverifiedSubLimit.Of(s.flagset) {
			s.LogVerbose(ctx, "Unverified user exceeded their submission limit")
			return -1, Statusf(401, "Users with unverified email cannot submit more than %d times per minute, please verify your email or wait", flags.UnverifiedSubLimit.Of(s.flagset))
		}
	}

	if contestID != nil {
		contest, err := s.Contest(ctx, *contestID)
		if err != nil || !s.IsContestVisible(author.Brief(), contest) {
			return -1, Statusf(404, "Couldn't find contest")
		}
		if !s.CanSubmitInContest(author.Brief(), contest) {
			return -1, Statusf(400, "Submitter cannot submit to contest")
		}
		if pb, err := s.ContestProblem(ctx, contest, author.Brief(), problem.ID); err != nil || pb == nil {
			return -1, Statusf(400, "Problem is not in contest")
		}
		cnt, _, err := s.RemainingSubmissionCount(ctx, contest, problem.ID, author.ID)
		if err != nil {
			return -1, err
		}
		if cnt <= 0 {
			return -1, Statusf(http.StatusTooManyRequests, "Max submission count for problem reached")
		}
		if !contest.IsTester(author.Brief()) && contest.SubmissionCooldown > 0 {
			t, err := s.LastSubmissionTime(ctx, kilonova.SubmissionFilter{
				ContestID: &contest.ID,
				UserID:    &author.ID,
			})
			if err != nil {
				return -1, err
			}
			if t != nil {
				if d := contest.SubmissionCooldown - time.Since(*t); d > 0 {
					return -1, Statusf(http.StatusTooManyRequests, "You are going too fast! Please wait %d more second(s) before submitting again.", int(d.Seconds())+1)
				}
			}
		}
	} else if !s.IsProblemFullyVisible(author.Brief(), problem) {
		// Check that the problem is fully visible (ie. outside of a contest medium)
		// Users may be able to bypass icpc penalties otherwise
		return -1, Statusf(400, "You cannot submit to a problem outside a contest while it's running")
	}

	if len(code) == 0 {
		return -1, Statusf(400, "Empty code")
	}

	langs, err := s.ProblemLanguages(ctx, problem, author.Brief())
	if err != nil {
		return -1, fmt.Errorf("could not get problem languages: %w", err)
	}
	if !slices.ContainsFunc(langs, func(a language.Lang) bool { return a.InternalName() == lang.InternalName() }) {
		return -1, Statusf(400, "Language not supported by problem")
	}

	fname := lang.DefaultFilename()
	// For now, accept this only for Java files
	if lang.InternalName() == "java" && codeFilename != "" {
		fname = codeFilename
	}

	files := []db.SubmissionUploadFile{
		{
			Filename: fname,
			Data:     code,
		},
	}
	if extraCode != nil {
		files = append(files, db.SubmissionUploadFile{
			Filename: extraCodeFilename,
			Data:     extraCode,
		})
	}

	// Add submission
	id, err := s.db.CreateSubmission(ctx, author.ID, problem, lang.InternalName(), files, contestID)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't create submission", slog.Any("err", err))
		return -1, fmt.Errorf("couldn't create submission")
	}

	if err := s.db.InitSubmission(ctx, id); err != nil {
		slog.WarnContext(ctx, "Couldn't initialize submission", slog.Any("err", err), slog.Int("subID", id))
		return -1, fmt.Errorf("couldn't initialize submission")
	}

	// Wake immediately to grade submission
	s.WakeGrader()

	return id, nil
}

func (s *BaseAPI) DeleteSubmission(ctx context.Context, subID int) error {
	if err := s.db.DeleteSubmission(ctx, subID); err != nil {
		slog.WarnContext(ctx, "Couldn't delete submission", slog.Any("err", err), slog.Int("subID", subID))
		return fmt.Errorf("failed to delete submission")
	}
	// Only now: a submission the grader is just taking from the queue is checked again before it runs.
	s.cancelEvaluation(subID)
	return nil
}

// CancelSubmission stops the evaluation of a submission, or takes it out of the queue.
func (s *BaseAPI) CancelSubmission(ctx context.Context, subID int) error {
	cancelled, err := s.db.CancelSubmission(ctx, subID)
	if err == nil && s.cancelEvaluation(subID) {
		// Again: the grader may have marked it as working in between.
		_, err = s.db.CancelSubmission(ctx, subID)
	}
	if err != nil {
		slog.WarnContext(ctx, "Couldn't cancel submission", slog.Any("err", err), slog.Int("subID", subID))
		return fmt.Errorf("couldn't cancel submission: %w", err)
	}
	if !cancelled {
		return Statusf(409, "The submission is already evaluated")
	}
	return nil
}

func (s *BaseAPI) cancelEvaluation(subID int) bool {
	return s.grader != nil && s.grader.Cancel(subID)
}

func (s *BaseAPI) ResetProblemSubmissions(ctx context.Context, problem *kilonova.Problem) error {
	if err := s.db.BulkUpdateSubmissions(ctx, kilonova.SubmissionFilter{ProblemID: &problem.ID}, kilonova.SubmissionUpdate{
		Status: kilonova.StatusReevaling,
	}); err != nil {
		slog.WarnContext(ctx, "Couldn't mark submissions for reevaluation", slog.Any("err", err))
		return fmt.Errorf("couldn't mark submissions for reevaluation: %w", err)
	}

	s.LogUserAction(ctx, "Reset problem submissions", slog.Any("problem", problem))

	// Wake grader to start processing immediately
	s.WakeGrader()
	return nil
}

func (s *BaseAPI) subVisibleRegardless(ctx context.Context, sub *kilonova.Submission, user *kilonova.UserBrief, subProblem *kilonova.Problem, checkSolved bool) bool {
	if sub == nil {
		return false
	}

	if !user.IsAuthed() {
		return false
	}

	if sub.IsEditor(user) {
		return true
	}

	if subProblem != nil && s.IsProblemEditor(user, subProblem) {
		return true
	}

	if !checkSolved {
		return false
	}

	score := s.db.MaxScore(ctx, user.ID, sub.ProblemID)
	return score.Equal(decimal.NewFromInt(100))
}

func (s *BaseAPI) isSubmissionVisible(ctx context.Context, sub *kilonova.Submission, subProblem *kilonova.Problem, userBrief *kilonova.UserBrief, checkIP bool) bool {
	if sub == nil {
		return false
	}

	if userBrief == nil || !userBrief.IsAuthed() {
		return false
	}

	checkSolved := true

	if checkIP && user.IPContext(ctx) != nil {
		whitelistedContests, err := s.db.Contests(ctx, kilonova.ContestFilter{
			Running:       true,
			Type:          kilonova.ContestTypeOfficial,
			WhitelistedIP: user.IPContext(ctx),
		})
		if err != nil {
			slog.WarnContext(ctx, "Couldn't check IP whitelist", slog.Any("err", err))
		} else if len(whitelistedContests) > 0 {
			// If IP is among the ones used by users inside a contest with whitelisted enabled
			// We distinguish two cases:
			//  1. It's the user's own submission inside the contest, in which case it's fine
			//  2. It's the user's own submission outside the contest, in which case we need to block

			// If the user is an editor for ALL contests at the IP, fallthrough to normal case
			editorAll := true
			contestSubmission := false
			for _, contest := range whitelistedContests {
				if !contest.IsEditor(userBrief) {
					editorAll = false
				}
				if sub.ContestID != nil && contest.ID == *sub.ContestID {
					contestSubmission = true
				}
			}
			if !editorAll {
				if !contestSubmission {
					// If submission not in one of the contests mentioned, block
					return false
				}
				if sub.UserID == userBrief.ID {
					// If submission is from the user themselves, allow
					return true
				}
				// Otherwise, block
				return false
			}

			// Don't show just because the user got 100
			checkSolved = false
		}
	}

	// If enabled that people see all source code
	// IsProblemFullyVisible is a workaround for when a contest is running but there are submissions that were not sent in the contest
	if flags.SubForEveryoneConfig.Of(s.flagset) && s.IsProblemFullyVisible(userBrief, subProblem) &&
		!slices.Contains(flags.SubForEveryoneBlacklist.Of(s.flagset), sub.ProblemID) {

		// Get number of running virtual contests where user is participant for this problem and the person trying to look is not a contest editor
		// If it returns a nonzero number of results, then we need to filter out
		numContests, err := s.ContestCount(ctx, kilonova.ContestFilter{
			Running:      true,
			ContestantID: &userBrief.ID,
			ProblemID:    &subProblem.ID,
			Type:         kilonova.ContestTypeVirtual,

			EditorID:  &userBrief.ID,
			NotEditor: true,
		})
		if err != nil {
			slog.WarnContext(ctx, "Couldn't get running contests", slog.Any("err", err))
		} else if numContests > 0 {
			// Only if it's their own submission
			// TODO: Ensure that submission contest is part of those contests
			return sub.ContestID != nil && sub.IsEditor(userBrief)
		}

		if sub.ContestID == nil {
			// If problem fully visible and submission not in contest, just show the source code
			return true
		}
		contest, err := s.Contest(ctx, *sub.ContestID)
		if err == nil {
			if contest.Ended() {
				// Or if it's from a contest that ended
				return true
			}
			if contest.IsEditor(userBrief) {
				// Contest editors should always be able to view submissions
				return true
			}
		}
	}

	return s.subVisibleRegardless(ctx, sub, userBrief, subProblem, checkSolved)
}

func (s *BaseAPI) filterSubmission(ctx context.Context, sub *kilonova.Submission, subProblem *kilonova.Problem, user *kilonova.UserBrief) {
	if sub == nil {
		return
	}
	if !s.isSubmissionVisible(ctx, sub, subProblem, user, false) {
		// sub.Code = ""
		sub.CompileMessage = nil
		sub.CodeSize = 0
	}
	if !s.IsProblemEditor(user, subProblem) {
		sub.CompileTime = nil
	}
}

func (s *BaseAPI) CreatePaste(ctx context.Context, sub *kilonova.Submission, user *kilonova.UserBrief) (string, error) {
	if !flags.PastesEnabled.Of(s.flagset) {
		return "", kilonova.ErrFeatureDisabled
	}
	paste := &kilonova.SubmissionPaste{Submission: sub, Author: user}
	if err := s.db.CreatePaste(ctx, paste); err != nil {
		return "", fmt.Errorf("couldn't create paste: %w", err)
	}
	return paste.ID, nil
}

func (s *BaseAPI) SubmissionPaste(ctx context.Context, id string) (*kilonova.SubmissionPaste, error) {
	if !flags.PastesEnabled.Of(s.flagset) {
		return nil, kilonova.ErrFeatureDisabled
	}
	paste, err := s.db.SubmissionPaste(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("couldn't get paste: %w", err)
	}
	if paste == nil {
		return nil, Statusf(404, "Couldn't find paste")
	}
	return paste, nil
}

func (s *BaseAPI) DeletePaste(ctx context.Context, id string) error {
	if !flags.PastesEnabled.Of(s.flagset) {
		return kilonova.ErrFeatureDisabled
	}
	if err := s.db.DeleteSubPaste(ctx, id); err != nil {
		return fmt.Errorf("couldn't delete paste: %w", err)
	}
	return nil
}

func (s *BaseAPI) SubmissionSubTasks(ctx context.Context, subID int) ([]*kilonova.SubmissionSubTask, error) {
	subs, err := s.db.SubmissionSubTasksBySubID(ctx, subID)
	if err != nil {
		return nil, fmt.Errorf("couldn't get submission subtasks: %w", err)
	}
	return subs, nil
}

func (s *BaseAPI) MaximumScoreSubTasks(ctx context.Context, problemID, userID int, contestID *int) ([]*kilonova.SubmissionSubTask, error) {
	subs, err := s.db.MaximumScoreSubTasks(ctx, problemID, userID, contestID)
	if err != nil {
		return nil, fmt.Errorf("couldn't get maximum subtasks: %w", err)
	}
	return subs, nil
}

func (s *BaseAPI) UpdateSubmissionSubtaskPercentage(ctx context.Context, id int, percentage decimal.Decimal) error {
	if err := s.db.UpdateSubmissionSubtaskPercentage(ctx, id, percentage); err != nil {
		return fmt.Errorf("couldn't update subtask percentage: %w", err)
	}
	return nil
}
