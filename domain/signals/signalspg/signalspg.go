// Package signalspg stores domain/signals in PostgreSQL.
//
// Writes of views and reveals check the user's objection themselves, whatever
// the caller checked before. They lock the user row (FOR SHARE), so a write that races
// SetOptOut either lands before its deletes or sees the objection.
package signalspg

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/jackc/pgx/v5"
)

type Repository struct{}

// unsolvedViewer selects user $1, unless they objected or have full score on problem $2.
const unsolvedViewer = `FROM users u
	WHERE u.id = $1 AND NOT u.activity_opt_out
		AND NOT EXISTS (SELECT 1 FROM max_scores WHERE user_id = $1 AND problem_id = $2 AND score = 100)
	FOR SHARE OF u`

// ReportActivity stores the first view of a problem or, when there is one, adds seconds of
// focused time to it. The total never exceeds the time since the first view.
func (Repository) ReportActivity(ctx context.Context, w postgres.Writer, userID, problemID, seconds int) error {
	_, err := w.Exec(ctx, `INSERT INTO problem_views (user_id, problem_id)
	SELECT u.id, $2::bigint `+unsolvedViewer+`
	ON CONFLICT (user_id, problem_id) DO UPDATE SET focused_seconds = LEAST(
		problem_views.focused_seconds + $3::integer,
		FLOOR(EXTRACT(EPOCH FROM NOW() - problem_views.first_viewed_at))::integer)`, userID, problemID, seconds)
	return err
}

// RecordReveal stores the first time the user was shown a kind of help.
func (Repository) RecordReveal(ctx context.Context, w postgres.Writer, userID, problemID int, kind signals.Kind) error {
	_, err := w.Exec(ctx, `INSERT INTO problem_reveals (user_id, problem_id, kind)
	SELECT u.id, $2::bigint, $3::text `+unsolvedViewer+`
	ON CONFLICT DO NOTHING`, userID, problemID, string(kind))
	return err
}

// SetVote stores or replaces an answer. Whether the user has full score is read here;
// v.Solved and v.CreatedAt are ignored, and so is v.UsedHelp without full score. The panel sends
// every answer on each save, so one that did not change keeps its time.
func (Repository) SetVote(ctx context.Context, w postgres.Writer, v signals.Vote) error {
	target := "(user_id, problem_id) WHERE versus_problem_id IS NULL"
	if v.VersusProblemID.IsSome() {
		target = "(user_id, problem_id, versus_problem_id) WHERE versus_problem_id IS NOT NULL"
	}
	_, err := w.Exec(ctx, `INSERT INTO difficulty_votes (user_id, problem_id, versus_problem_id, answer, used_help, solved)
	SELECT $1::bigint, $2::bigint, $3::bigint, $4::smallint, CASE WHEN s.solved THEN $5::boolean END, s.solved
		FROM (SELECT EXISTS (SELECT 1 FROM max_scores WHERE user_id = $1 AND problem_id = $2 AND score = 100) AS solved) s
	ON CONFLICT `+target+` DO UPDATE
		SET answer = EXCLUDED.answer, used_help = EXCLUDED.used_help, solved = EXCLUDED.solved, created_at = NOW()
		WHERE difficulty_votes.answer <> EXCLUDED.answer
			OR (EXCLUDED.solved AND (difficulty_votes.used_help, difficulty_votes.solved) IS DISTINCT FROM (EXCLUDED.used_help, true))`,
		v.UserID, v.ProblemID, v.VersusProblemID, int(v.Answer), v.UsedHelp)
	return err
}

// DeleteVote removes a comparison or, when versusID is None, the answer about the problem itself.
func (Repository) DeleteVote(ctx context.Context, w postgres.Writer, userID, problemID int, versusID opt.Option[int]) error {
	_, err := w.Exec(ctx, `DELETE FROM difficulty_votes
		WHERE user_id = $1 AND problem_id = $2 AND versus_problem_id IS NOT DISTINCT FROM $3::bigint`, userID, problemID, versusID)
	return err
}

func (Repository) DeleteVotes(ctx context.Context, w postgres.Writer, userID int) error {
	_, err := w.Exec(ctx, "DELETE FROM difficulty_votes WHERE user_id = $1", userID)
	return err
}

// ProblemVotes returns what the user answered about a problem, latest first.
func (Repository) ProblemVotes(ctx context.Context, r postgres.Reader, userID, problemID int) ([]signals.Vote, error) {
	return postgres.Collect[signals.Vote](ctx, r, votesQuery+" WHERE user_id = $1 AND problem_id = $2 ORDER BY created_at DESC", userID, problemID)
}

// ComparisonTarget is the problem of the user's most recent full-score submission since the
// given time, other than problemID and not yet compared with it.
func (Repository) ComparisonTarget(ctx context.Context, r postgres.Reader, userID, problemID int, since time.Time) (opt.Option[int], error) {
	rows, _ := r.Query(ctx, `SELECT problem_id FROM submissions s
		WHERE user_id = $1 AND problem_id <> $2 AND score = 100 AND status = 'finished' AND created_at >= $3
			AND NOT EXISTS (SELECT 1 FROM difficulty_votes v
				WHERE v.user_id = $1 AND v.problem_id = $2 AND v.versus_problem_id = s.problem_id)
		ORDER BY created_at DESC, id DESC LIMIT 1`, userID, problemID, since)
	return postgres.Optional(pgx.CollectOneRow(rows, pgx.RowTo[int]))
}

// SetOptOut stores the user's objection to activity data and, when it is turned on, deletes
// what was recorded. Difficulty votes stay. It must run in a transaction: on the pool, a failure
// could keep the objection without the deletes. The update comes first, for its lock.
func (Repository) SetOptOut(ctx context.Context, w postgres.Writer, userID int, on bool) error {
	queries := []string{"UPDATE users SET activity_opt_out = true WHERE id = $1",
		"DELETE FROM problem_views WHERE user_id = $1",
		"DELETE FROM problem_reveals WHERE user_id = $1"}
	if !on {
		queries = []string{"UPDATE users SET activity_opt_out = false WHERE id = $1"}
	}
	for _, q := range queries {
		if _, err := w.Exec(ctx, q, userID); err != nil {
			return err
		}
	}
	return nil
}

// Fold deletes the activity data recorded before cutoff, counting it into the problem's
// aggregate where enough users contributed. Each statement counts and deletes atomically,
// so running it again, or twice at once, counts nothing twice.
func (Repository) Fold(ctx context.Context, w postgres.Writer, cutoff time.Time) error {
	if _, err := w.Exec(ctx, `WITH due AS (
		DELETE FROM problem_views WHERE first_viewed_at < $1 RETURNING user_id, problem_id, focused_seconds
	), revealed AS (
		DELETE FROM problem_reveals r USING due
			WHERE r.user_id = due.user_id AND r.problem_id = due.problem_id
			RETURNING r.user_id, r.problem_id, r.kind
	), viewers AS (
		SELECT problem_id, focused_seconds,
			EXISTS (SELECT 1 FROM max_scores ms WHERE ms.user_id = due.user_id AND ms.problem_id = due.problem_id AND ms.score = 100) AS solved,
			EXISTS (SELECT 1 FROM revealed r WHERE r.user_id = due.user_id AND r.problem_id = due.problem_id AND r.kind = 'tags') AS tags,
			EXISTS (SELECT 1 FROM revealed r WHERE r.user_id = due.user_id AND r.problem_id = due.problem_id AND r.kind <> 'tags') AS helped
		FROM due
	) INSERT INTO problem_signal_aggregates AS agg
		(problem_id, viewers, solvers, tag_solvers, helped_solvers, focused_seconds_solvers, focused_seconds_others)
	SELECT problem_id, COUNT(*), COUNT(*) FILTER (WHERE solved),
			COUNT(*) FILTER (WHERE solved AND tags), COUNT(*) FILTER (WHERE solved AND helped),
			COALESCE(SUM(focused_seconds) FILTER (WHERE solved), 0), COALESCE(SUM(focused_seconds) FILTER (WHERE NOT solved), 0)
		FROM viewers GROUP BY problem_id HAVING COUNT(*) >= $2
	ON CONFLICT (problem_id) DO UPDATE SET
		viewers = agg.viewers + EXCLUDED.viewers,
		solvers = agg.solvers + EXCLUDED.solvers,
		tag_solvers = agg.tag_solvers + EXCLUDED.tag_solvers,
		helped_solvers = agg.helped_solvers + EXCLUDED.helped_solvers,
		focused_seconds_solvers = agg.focused_seconds_solvers + EXCLUDED.focused_seconds_solvers,
		focused_seconds_others = agg.focused_seconds_others + EXCLUDED.focused_seconds_others,
		updated_at = NOW()`, cutoff, signals.MinGroup); err != nil {
		return fmt.Errorf("couldn't fold views: %w", err)
	}

	// Reveals without a view, or older than it.
	if _, err := w.Exec(ctx, "DELETE FROM problem_reveals WHERE revealed_at < $1", cutoff); err != nil {
		return fmt.Errorf("couldn't delete old reveals: %w", err)
	}

	return nil
}

const (
	viewsQuery   = "SELECT user_id, problem_id, first_viewed_at, focused_seconds FROM problem_views"
	revealsQuery = "SELECT user_id, problem_id, kind, revealed_at FROM problem_reveals"
	votesQuery   = "SELECT user_id, problem_id, versus_problem_id, answer, used_help, solved, created_at FROM difficulty_votes"
)

// The bulk readers below are for the rating engine. They stream every stored row, ordered by
// problem, then user. A missing row means unknown, never "did not happen".

func (Repository) Views(ctx context.Context, r postgres.Reader) iter.Seq2[signals.View, error] {
	return postgres.Stream[signals.View](ctx, r, viewsQuery+" ORDER BY problem_id, user_id")
}

func (Repository) Reveals(ctx context.Context, r postgres.Reader) iter.Seq2[signals.Reveal, error] {
	return postgres.Stream[signals.Reveal](ctx, r, revealsQuery+" ORDER BY problem_id, user_id, kind")
}

// Votes includes those of users who objected to activity data.
func (Repository) Votes(ctx context.Context, r postgres.Reader) iter.Seq2[signals.Vote, error] {
	return postgres.Stream[signals.Vote](ctx, r, votesQuery+" ORDER BY problem_id, user_id, versus_problem_id NULLS FIRST")
}

func (Repository) Aggregates(ctx context.Context, r postgres.Reader) ([]signals.Aggregate, error) {
	return postgres.Collect[signals.Aggregate](ctx, r, "SELECT * FROM problem_signal_aggregates ORDER BY problem_id")
}

// Export returns everything stored about one user.
func (Repository) Export(ctx context.Context, r postgres.Reader, userID int) (*signals.Export, error) {
	views, err := postgres.Collect[signals.View](ctx, r, viewsQuery+" WHERE user_id = $1 ORDER BY problem_id", userID)
	if err != nil {
		return nil, err
	}
	reveals, err := postgres.Collect[signals.Reveal](ctx, r, revealsQuery+" WHERE user_id = $1 ORDER BY problem_id, revealed_at", userID)
	if err != nil {
		return nil, err
	}
	votes, err := postgres.Collect[signals.Vote](ctx, r, votesQuery+" WHERE user_id = $1 ORDER BY problem_id, created_at", userID)
	if err != nil {
		return nil, err
	}
	return signals.NewExport(views, reveals, votes), nil
}
