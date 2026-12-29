package signalspg_test

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/domain/signals/signalspg"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// Users 1 to 60 and problems 1 to 9. User 1 works on them, user 2 objected and has a stray
// caller, user 3 is a solver.
const (
	alice, objector, solver = 1, 2, 3
)

type fixture struct {
	*testing.T
	conn *postgres.DB
	pool *pgxpool.Pool
	repo signalspg.Repository
}

func setup(t *testing.T, schema string) fixture {
	f := fixture{T: t, conn: testdb.Open(t, schema, 0)}
	f.pool = f.conn.Pool()
	f.exec(`INSERT INTO users (id, name, email, password) SELECT i, 'u' || i, i || '@x', '' FROM generate_series(1, 60) i;
		INSERT INTO problems (id, name, test_name, visible) SELECT i, 'p' || i, 'p' || i, true FROM generate_series(1, 9) i;
		UPDATE users SET activity_opt_out = true WHERE id = 2;`)
	return f
}

func (f fixture) exec(query string, args ...any) {
	f.Helper()
	_, err := f.pool.Exec(f.Context(), query, args...)
	require.NoError(f, err)
}

func (f fixture) count(query string, args ...any) (n int) {
	f.Helper()
	require.NoError(f, f.pool.QueryRow(f.Context(), "SELECT COUNT(*) FROM "+query, args...).Scan(&n))
	return n
}

// setOptOut runs SetOptOut as the service does, and then fails with the given error, if any.
func (f fixture) setOptOut(userID int, on bool, failure error) error {
	return f.conn.ReadWriteExec(f.Context(), userID, func(ctx context.Context, tx postgres.Writer, userID int) error {
		require.NoError(f, f.repo.SetOptOut(ctx, tx, userID, on))
		return failure
	})
}

// submit adds a finished submission, which updates max_scores through its trigger.
func (f fixture) submit(id, userID, problemID, score int, at time.Time) {
	f.Helper()
	f.exec(`INSERT INTO submissions (id, user_id, problem_id, language, status, score, created_at)
		VALUES ($1, $2, $3, 'cpp', 'finished', $4, $5)`, id, userID, problemID, score, at)
}

func all[T any](t *testing.T, seq iter.Seq2[T, error]) []T {
	t.Helper()
	var out []T
	for v, err := range seq {
		require.NoError(t, err)
		out = append(out, v)
	}
	return out
}

func TestMigration(t *testing.T) {
	conn := testdb.Open(t, "kn_signals_migration", 18)
	ctx := t.Context()
	_, err := conn.Pool().Exec(ctx, `INSERT INTO users (id, name, email, password) VALUES (1, 'a', 'a@x', '');
		INSERT INTO problems (id, name, test_name) VALUES (1, 'p', 'p');
		INSERT INTO submissions (id, user_id, problem_id, language) VALUES (1, 1, 1, 'cpp');`)
	require.NoError(t, err)
	testdb.Migrate(t, conn, 18, 19)

	var optOut bool
	require.NoError(t, conn.Pool().QueryRow(ctx, "SELECT activity_opt_out FROM users").Scan(&optOut))
	require.False(t, optOut)

	_, err = conn.Pool().Exec(ctx, "INSERT INTO problem_reveals (user_id, problem_id, kind) VALUES (1, 1, 'other')")
	require.ErrorContains(t, err, "check constraint")
	_, err = conn.Pool().Exec(ctx, "INSERT INTO difficulty_votes (user_id, problem_id, answer, solved) VALUES (1, 1, 2, false)")
	require.ErrorContains(t, err, "check constraint")
}

func TestReportActivity(t *testing.T) {
	f := setup(t, "kn_signals_activity")
	ctx := t.Context()
	view := func() signals.View {
		vs := all(t, f.repo.Views(ctx, f.pool))
		require.Len(t, vs, 1)
		return vs[0]
	}
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, alice, 1, 600))
	first := view()
	require.Zero(t, first.FocusedSeconds)
	require.WithinDuration(t, time.Now(), first.FirstViewedAt, time.Minute)

	f.exec("UPDATE problem_views SET first_viewed_at = first_viewed_at - interval '100 seconds'")
	first = view()
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, alice, 1, 60))
	require.Equal(t, 60, view().FocusedSeconds)
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, alice, 1, 120))
	require.InDelta(t, 100, view().FocusedSeconds, 5, "never more than the time since the first view")
	require.Equal(t, first.FirstViewedAt, view().FirstViewedAt)

	f.submit(1, solver, 1, 100, time.Now())
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, objector, 1, 60))
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, solver, 1, 60))
	before := view().FocusedSeconds
	f.submit(2, alice, 1, 100, time.Now())
	f.exec("UPDATE problem_views SET first_viewed_at = first_viewed_at - interval '1 hour'")
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, alice, 1, 60))
	require.Equal(t, before, view().FocusedSeconds, "a page left open after solving adds nothing")
}

func TestRecordReveal(t *testing.T) {
	f := setup(t, "kn_signals_reveal")
	ctx := t.Context()
	f.submit(1, solver, 1, 100, time.Now())
	for _, uid := range []int{alice, objector, solver} {
		require.NoError(t, f.repo.RecordReveal(ctx, f.pool, uid, 1, signals.KindEditorial))
	}
	first := all(t, f.repo.Reveals(ctx, f.pool))
	require.Len(t, first, 1)
	require.Equal(t, alice, first[0].UserID)
	require.NoError(t, f.repo.RecordReveal(ctx, f.pool, alice, 1, signals.KindEditorial))
	require.Equal(t, first, all(t, f.repo.Reveals(ctx, f.pool)), "the first time is kept")
	require.NoError(t, f.repo.RecordReveal(ctx, f.pool, alice, 1, signals.KindTags))
	require.Len(t, all(t, f.repo.Reveals(ctx, f.pool)), 2)
}

func TestVotes(t *testing.T) {
	f := setup(t, "kn_signals_votes")
	ctx := t.Context()
	yes, two, three := opt.Some(true), opt.Some(2), opt.Some(3)
	vote := func(v signals.Vote) {
		t.Helper()
		v.UserID, v.ProblemID = objector, 1 // objecting to activity data does not concern votes
		require.NoError(t, f.repo.SetVote(ctx, f.pool, v))
	}
	stored := func() []signals.Vote {
		vs, err := f.repo.ProblemVotes(ctx, f.pool, objector, 1)
		require.NoError(t, err)
		return vs
	}

	vote(signals.Vote{Answer: signals.Easier, UsedHelp: yes})
	require.Len(t, stored(), 1)
	require.False(t, stored()[0].Solved)
	require.Equal(t, opt.None[bool](), stored()[0].UsedHelp, "the help question is for solvers")

	f.exec("UPDATE difficulty_votes SET created_at = NOW() - interval '1 year'")
	f.submit(1, objector, 1, 100, time.Now())
	vote(signals.Vote{Answer: signals.Same, UsedHelp: yes})
	require.Len(t, stored(), 1, "replaced, not added")
	require.Equal(t, signals.Same, stored()[0].Answer)
	require.True(t, stored()[0].Solved)
	require.Equal(t, yes, stored()[0].UsedHelp)
	require.WithinDuration(t, time.Now(), stored()[0].CreatedAt, time.Minute)

	f.exec("UPDATE difficulty_votes SET created_at = NOW() - interval '1 year'")
	old := stored()
	vote(signals.Vote{Answer: signals.Same, UsedHelp: yes})
	require.Equal(t, old, stored(), "saving the same answer again changes nothing")
	f.exec("UPDATE submissions SET score = 40 WHERE user_id = $1", objector)
	vote(signals.Vote{Answer: signals.Same})
	require.Equal(t, old, stored(), "nor does it without full score, when the help question is not asked")
	f.exec("UPDATE submissions SET score = 100 WHERE user_id = $1", objector)
	vote(signals.Vote{Answer: signals.Same})
	require.Equal(t, opt.None[bool](), stored()[0].UsedHelp, "the help answer alone can change")
	require.WithinDuration(t, time.Now(), stored()[0].CreatedAt, time.Minute)

	vote(signals.Vote{Answer: signals.Harder, VersusProblemID: two})
	vote(signals.Vote{Answer: signals.Easier, VersusProblemID: two})
	vote(signals.Vote{Answer: signals.Easier, VersusProblemID: three})
	require.Len(t, stored(), 3, "one per ordered pair")

	require.NoError(t, f.repo.DeleteVote(ctx, f.pool, objector, 1, two))
	require.Len(t, stored(), 2)
	require.NoError(t, f.repo.DeleteVote(ctx, f.pool, objector, 1, opt.None[int]()))
	require.Len(t, stored(), 1)
	require.Equal(t, three, stored()[0].VersusProblemID)

	require.NoError(t, f.repo.SetVote(ctx, f.pool, signals.Vote{UserID: alice, ProblemID: 1}))
	require.NoError(t, f.repo.DeleteVotes(ctx, f.pool, objector))
	require.Empty(t, stored())
	require.Equal(t, 1, f.count("difficulty_votes"), "other users' answers stay")
}

func TestComparisonTarget(t *testing.T) {
	f := setup(t, "kn_signals_target")
	ctx, now := t.Context(), time.Now()
	target := func() opt.Option[int] {
		id, err := f.repo.ComparisonTarget(ctx, f.pool, alice, 1, now.Add(-signals.CompareWindow))
		require.NoError(t, err)
		return id
	}
	f.submit(1, alice, 1, 100, now)                                       // the problem itself
	f.submit(2, alice, 2, 60, now)                                        // not solved
	f.submit(3, alice, 3, 100, now.Add(-signals.CompareWindow-time.Hour)) // too long ago
	f.submit(4, solver, 4, 100, now)                                      // someone else's
	require.Equal(t, opt.None[int](), target())
	f.submit(5, alice, 5, 100, now.Add(-48*time.Hour))
	f.submit(6, alice, 6, 100, now.Add(-24*time.Hour))
	require.Equal(t, opt.Some(6), target(), "the most recent")
	require.NoError(t, f.repo.SetVote(ctx, f.pool, signals.Vote{UserID: alice, ProblemID: 1, VersusProblemID: opt.Some(6)}))
	require.Equal(t, opt.Some(5), target(), "the most recent not yet compared")
}

func TestSetOptOut(t *testing.T) {
	f := setup(t, "kn_signals_optout")
	ctx := t.Context()
	for uid := alice; uid <= solver; uid += 2 { // alice and solver
		f.submit(uid, uid, 1, 0, time.Now())
		require.NoError(t, f.repo.ReportActivity(ctx, f.pool, uid, 1, 0))
		require.NoError(t, f.repo.RecordReveal(ctx, f.pool, uid, 1, signals.KindTags))
		require.NoError(t, f.repo.SetVote(ctx, f.pool, signals.Vote{UserID: uid, ProblemID: 1}))
	}
	failure := errors.New("later step")
	require.Equal(t, failure, f.setOptOut(alice, true, failure))
	require.Zero(t, f.count("users WHERE id = $1 AND activity_opt_out", alice))
	require.Equal(t, 2, f.count("problem_views"))
	require.Equal(t, 2, f.count("problem_reveals"))

	require.NoError(t, f.setOptOut(alice, true, nil))
	for name, n := range map[string]int{
		"views":   len(all(t, f.repo.Views(ctx, f.pool))),
		"reveals": len(all(t, f.repo.Reveals(ctx, f.pool))),
	} {
		require.Equal(t, 1, n, "only the other user's %s are left", name)
	}
	require.Len(t, all(t, f.repo.Votes(ctx, f.pool)), 2, "votes of any author")
	require.Equal(t, 2, f.count("submissions"))

	exp, err := f.repo.Export(ctx, f.pool, alice)
	require.NoError(t, err)
	require.Empty(t, exp.Problems)
	require.Len(t, exp.Answers, 1)

	require.NoError(t, f.setOptOut(alice, false, nil))
	require.Len(t, all(t, f.repo.Views(ctx, f.pool)), 1, "nothing comes back")
	require.NoError(t, f.repo.ReportActivity(ctx, f.pool, alice, 1, 0))
	require.Len(t, all(t, f.repo.Views(ctx, f.pool)), 2, "collection resumes")
}

// A write that is in flight when the user objects must not survive the objection.
func TestSetOptOutRace(t *testing.T) {
	f := setup(t, "kn_signals_race")
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "UPDATE users SET activity_opt_out = true WHERE id = $1", alice)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() { done <- f.repo.ReportActivity(ctx, f.pool, alice, 1, 0) }()
	select {
	case <-done:
		t.Fatal("the write must wait for the objection")
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-done)
	require.Zero(t, f.count("problem_views"))
}

func TestDeletion(t *testing.T) {
	f := setup(t, "kn_signals_delete")
	ctx := t.Context()
	for _, uid := range []int{alice, solver} {
		for pb := 1; pb <= 3; pb++ {
			require.NoError(t, f.repo.ReportActivity(ctx, f.pool, uid, pb, 0))
			require.NoError(t, f.repo.RecordReveal(ctx, f.pool, uid, pb, signals.KindTags))
			require.NoError(t, f.repo.SetVote(ctx, f.pool, signals.Vote{UserID: uid, ProblemID: pb}))
		}
		require.NoError(t, f.repo.SetVote(ctx, f.pool, signals.Vote{UserID: uid, ProblemID: 1, VersusProblemID: opt.Some(2)}))
	}
	f.exec("INSERT INTO problem_signal_aggregates (problem_id, viewers) VALUES (1, 7), (2, 7)")

	f.exec("DELETE FROM users WHERE id = $1", alice)
	for _, table := range []string{"problem_views", "problem_reveals", "difficulty_votes"} {
		require.Zero(t, f.count(table+" WHERE user_id = $1", alice), table)
	}
	require.Equal(t, 2, f.count("problem_signal_aggregates WHERE viewers = 7"))

	f.exec("DELETE FROM problems WHERE id = 2")
	for _, table := range []string{"problem_views", "problem_reveals", "problem_signal_aggregates"} {
		require.Zero(t, f.count(table+" WHERE problem_id = 2"), table)
	}
	require.Equal(t, 2, f.count("difficulty_votes"), "problems 1 and 3; the comparison with 2 is gone")
}

func TestFold(t *testing.T) {
	f := setup(t, "kn_signals_fold")
	ctx := t.Context()
	cutoff := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	old, recent := cutoff.Add(-time.Hour), cutoff

	// Problem 1: 40 due viewers, 25 of them solvers, 10 of those with an editorial and 4 with tags.
	f.exec("INSERT INTO problem_views SELECT i, 1, $1, 10 FROM generate_series(1, 40) i", old)
	f.exec("INSERT INTO max_scores (user_id, problem_id, score) SELECT i, 1, 100 FROM generate_series(1, 25) i")
	// Reveals newer than the cutoff still leave with their view.
	f.exec("INSERT INTO problem_reveals SELECT i, 1, 'editorial', $1 FROM generate_series(1, 10) i", recent.Add(time.Hour))
	f.exec("INSERT INTO problem_reveals SELECT i, 1, 'solution', $1 FROM generate_series(1, 5) i", old)
	f.exec("INSERT INTO problem_reveals SELECT i, 1, 'tags', $1 FROM generate_series(22, 30) i", old)
	// Problem 2: too few. Problem 3: an old and a new reveal without a view. Problem 4: not due.
	f.exec("INSERT INTO problem_views SELECT i, 2, $1, 10 FROM generate_series(1, 3) i", old)
	f.exec("INSERT INTO problem_reveals VALUES (1, 3, 'tags', $1), (2, 3, 'tags', $2)", old, recent)
	f.exec("INSERT INTO problem_views SELECT i, 4, $1, 10 FROM generate_series(1, 6) i", recent)
	f.exec("INSERT INTO difficulty_votes VALUES (1, 1, NULL, 1, NULL, true, $1), (1, 1, 2, 1, NULL, true, $1)", old.AddDate(-2, 0, 0))
	votes := all(t, f.repo.Votes(ctx, f.pool))

	aggregates := func() []signals.Aggregate {
		aggs, err := f.repo.Aggregates(ctx, f.pool)
		require.NoError(t, err)
		for i := range aggs {
			aggs[i].UpdatedAt = time.Time{}
		}
		return aggs
	}
	want := []signals.Aggregate{
		{ProblemID: 1, Viewers: 40, Solvers: 25, TagSolvers: 4, HelpedSolvers: 10, FocusedSecondsSolvers: 250, FocusedSecondsOthers: 150},
	}
	for run := 1; run <= 2; run++ {
		require.NoError(t, f.repo.Fold(ctx, f.pool, cutoff))
		require.Equal(t, want, aggregates(), "run %d", run)
		require.Equal(t, 6, f.count("problem_views"))
		require.Equal(t, 6, f.count("problem_views WHERE problem_id = 4"))
		require.Equal(t, 1, f.count("problem_reveals"))
		require.Equal(t, votes, all(t, f.repo.Votes(ctx, f.pool)))
	}

	// A later batch adds to the same row.
	f.exec("INSERT INTO problem_views SELECT i, 1, $1, 1 FROM generate_series(41, 45) i", old)
	require.NoError(t, f.repo.Fold(ctx, f.pool, cutoff))
	require.Equal(t, 45, aggregates()[0].Viewers)
	require.EqualValues(t, 155, aggregates()[0].FocusedSecondsOthers)
}

func TestBulkReaders(t *testing.T) {
	f := setup(t, "kn_signals_bulk")
	ctx := t.Context()
	f.exec("INSERT INTO problem_views (user_id, problem_id) VALUES (5, 2), (4, 2), (9, 1)")
	views := all(t, f.repo.Views(ctx, f.pool))
	require.Len(t, views, 3)
	for i, want := range [][2]int{{1, 9}, {2, 4}, {2, 5}} {
		require.Equal(t, want, [2]int{views[i].ProblemID, views[i].UserID}, "problem, then user")
	}
	for range f.repo.Views(ctx, f.pool) {
		break // stopping early must release the connection
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, err := range f.repo.Views(canceled, f.pool) {
		require.True(t, err != nil && strings.Contains(err.Error(), "cancel"), "errors reach the caller: %v", err)
	}
}
