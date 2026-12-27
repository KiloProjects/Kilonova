// Package signalspg stores domain/signals in PostgreSQL.
//
// Writes of views and reveals check the user's objection themselves, whatever
// the caller checked before. They lock the user row (FOR SHARE), so a write that races
// SetOptOut either lands before its deletes or sees the objection.
package signalspg

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	conn *pgxpool.Pool
}

func NewRepository(conn *postgres.DB) *Repository {
	return &Repository{conn: conn.Pool()}
}

// unsolvedViewer selects user $1, unless they objected or have full score on problem $2.
const unsolvedViewer = `FROM users u
	WHERE u.id = $1 AND NOT u.activity_opt_out
		AND NOT EXISTS (SELECT 1 FROM max_scores WHERE user_id = $1 AND problem_id = $2 AND score = 100)
	FOR SHARE OF u`

// ReportActivity stores the first view of a problem or, when there is one, adds seconds of
// focused time to it. The total never exceeds the time since the first view.
func (r *Repository) ReportActivity(ctx context.Context, userID, problemID, seconds int) error {
	_, err := r.conn.Exec(ctx, `INSERT INTO problem_views (user_id, problem_id)
	SELECT u.id, $2::bigint `+unsolvedViewer+`
	ON CONFLICT (user_id, problem_id) DO UPDATE SET focused_seconds = LEAST(
		problem_views.focused_seconds + $3::integer,
		FLOOR(EXTRACT(EPOCH FROM NOW() - problem_views.first_viewed_at))::integer)`, userID, problemID, seconds)
	return err
}

// RecordReveal stores the first time the user was shown a kind of help.
func (r *Repository) RecordReveal(ctx context.Context, userID, problemID int, kind signals.Kind) error {
	_, err := r.conn.Exec(ctx, `INSERT INTO problem_reveals (user_id, problem_id, kind)
	SELECT u.id, $2::bigint, $3::text `+unsolvedViewer+`
	ON CONFLICT DO NOTHING`, userID, problemID, string(kind))
	return err
}

// SetVote stores or replaces an answer. Whether the user has full score is read here;
// v.Solved and v.CreatedAt are ignored, and so is v.UsedHelp without full score.
func (r *Repository) SetVote(ctx context.Context, v signals.Vote) error {
	target := "(user_id, problem_id) WHERE versus_problem_id IS NULL"
	if v.VersusProblemID != nil {
		target = "(user_id, problem_id, versus_problem_id) WHERE versus_problem_id IS NOT NULL"
	}
	_, err := r.conn.Exec(ctx, `INSERT INTO difficulty_votes (user_id, problem_id, versus_problem_id, answer, used_help, solved)
	SELECT $1::bigint, $2::bigint, $3::bigint, $4::smallint, CASE WHEN s.solved THEN $5::boolean END, s.solved
		FROM (SELECT EXISTS (SELECT 1 FROM max_scores WHERE user_id = $1 AND problem_id = $2 AND score = 100) AS solved) s
	ON CONFLICT `+target+` DO UPDATE
		SET answer = EXCLUDED.answer, used_help = EXCLUDED.used_help, solved = EXCLUDED.solved, created_at = NOW()`,
		v.UserID, v.ProblemID, v.VersusProblemID, int(v.Answer), v.UsedHelp)
	return err
}

// DeleteVote removes a comparison or, when versusID is nil, the answer about the problem itself.
func (r *Repository) DeleteVote(ctx context.Context, userID, problemID int, versusID *int) error {
	_, err := r.conn.Exec(ctx, `DELETE FROM difficulty_votes
		WHERE user_id = $1 AND problem_id = $2 AND versus_problem_id IS NOT DISTINCT FROM $3::bigint`, userID, problemID, versusID)
	return err
}

func (r *Repository) DeleteVotes(ctx context.Context, userID int) error {
	_, err := r.conn.Exec(ctx, "DELETE FROM difficulty_votes WHERE user_id = $1", userID)
	return err
}

// ProblemVotes returns what the user answered about a problem, latest first.
func (r *Repository) ProblemVotes(ctx context.Context, userID, problemID int) ([]signals.Vote, error) {
	return collect[signals.Vote](ctx, r.conn, votesQuery+" WHERE user_id = $1 AND problem_id = $2 ORDER BY created_at DESC", userID, problemID)
}

// ComparisonTarget is the problem of the user's most recent full-score submission since the
// given time, other than problemID and not yet compared with it. It is 0 when there is none.
func (r *Repository) ComparisonTarget(ctx context.Context, userID, problemID int, since time.Time) (int, error) {
	var id int
	err := r.conn.QueryRow(ctx, `SELECT problem_id FROM submissions s
		WHERE user_id = $1 AND problem_id <> $2 AND score = 100 AND status = 'finished' AND created_at >= $3
			AND NOT EXISTS (SELECT 1 FROM difficulty_votes v
				WHERE v.user_id = $1 AND v.problem_id = $2 AND v.versus_problem_id = s.problem_id)
		ORDER BY created_at DESC, id DESC LIMIT 1`, userID, problemID, since).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// SetOptOut stores the user's objection to activity data and, when it is turned on, deletes
// what was recorded. Difficulty votes stay.
func (r *Repository) SetOptOut(ctx context.Context, userID int, on bool) error {
	return pgx.BeginFunc(ctx, r.conn, func(tx pgx.Tx) error {
		queries := []string{"UPDATE users SET activity_opt_out = true WHERE id = $1",
			"DELETE FROM problem_views WHERE user_id = $1",
			"DELETE FROM problem_reveals WHERE user_id = $1"}
		if !on {
			queries = []string{"UPDATE users SET activity_opt_out = false WHERE id = $1"}
		}
		for _, q := range queries {
			if _, err := tx.Exec(ctx, q, userID); err != nil {
				return err
			}
		}
		return nil
	})
}

// Fold deletes the activity data recorded before cutoff, counting it into the problem's
// aggregate where enough users contributed. Each statement counts and deletes atomically,
// so running it again, or twice at once, counts nothing twice.
func (r *Repository) Fold(ctx context.Context, cutoff time.Time) error {
	if _, err := r.conn.Exec(ctx, `WITH due AS (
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
	if _, err := r.conn.Exec(ctx, "DELETE FROM problem_reveals WHERE revealed_at < $1", cutoff); err != nil {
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

func (r *Repository) Views(ctx context.Context) iter.Seq2[signals.View, error] {
	return stream[signals.View](ctx, r.conn, viewsQuery+" ORDER BY problem_id, user_id")
}

func (r *Repository) Reveals(ctx context.Context) iter.Seq2[signals.Reveal, error] {
	return stream[signals.Reveal](ctx, r.conn, revealsQuery+" ORDER BY problem_id, user_id, kind")
}

// Votes includes those of users who objected to activity data.
func (r *Repository) Votes(ctx context.Context) iter.Seq2[signals.Vote, error] {
	return stream[signals.Vote](ctx, r.conn, votesQuery+" ORDER BY problem_id, user_id, versus_problem_id NULLS FIRST")
}

func (r *Repository) Aggregates(ctx context.Context) ([]signals.Aggregate, error) {
	return collect[signals.Aggregate](ctx, r.conn, "SELECT * FROM problem_signal_aggregates ORDER BY problem_id")
}

// Export returns everything stored about one user.
func (r *Repository) Export(ctx context.Context, userID int) (*signals.Export, error) {
	views, err := collect[signals.View](ctx, r.conn, viewsQuery+" WHERE user_id = $1 ORDER BY problem_id", userID)
	if err != nil {
		return nil, err
	}
	reveals, err := collect[signals.Reveal](ctx, r.conn, revealsQuery+" WHERE user_id = $1 ORDER BY problem_id, revealed_at", userID)
	if err != nil {
		return nil, err
	}
	votes, err := collect[signals.Vote](ctx, r.conn, votesQuery+" WHERE user_id = $1 ORDER BY problem_id, created_at", userID)
	if err != nil {
		return nil, err
	}
	return signals.NewExport(views, reveals, votes), nil
}

func collect[T any](ctx context.Context, conn *pgxpool.Pool, query string, args ...any) ([]T, error) {
	rows, _ := conn.Query(ctx, query, args...)
	return pgx.CollectRows(rows, pgx.RowToStructByNameLax[T])
}

func stream[T any](ctx context.Context, conn *pgxpool.Pool, query string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		rows, _ := conn.Query(ctx, query)
		defer rows.Close()
		for rows.Next() {
			v, err := pgx.RowToStructByNameLax[T](rows)
			if !yield(v, err) || err != nil {
				return
			}
		}
		if err := rows.Err(); err != nil {
			var zero T
			yield(zero, err)
		}
	}
}
