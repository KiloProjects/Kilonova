package sudoapi_test

import (
	"testing"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

func TestSignalViewers(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_viewers")
	ctx := t.Context()
	pb, err := e.Base.Problem(ctx, sudoapitest.Problem)
	require.NoError(t, err)
	load := func(id int) *kilonova.UserFull {
		u, err := e.Base.UserFull(ctx, id)
		require.NoError(t, err)
		return u
	}
	alice, bob := load(sudoapitest.Alice), load(sudoapitest.Bob)
	require.False(t, alice.ActivityOptOut)

	require.False(t, e.Base.TracksActivity(alice, pb), "off by default")
	require.False(t, e.Base.CanAnswerDifficulty(alice.Brief(), pb), "off by default")

	// Each flag governs its own half.
	e.SetFlag(flags.SignalsEnabled, true)
	require.True(t, e.Base.TracksActivity(alice, pb))
	require.False(t, e.Base.CanAnswerDifficulty(alice.Brief(), pb))
	e.SetFlag(flags.SignalsEnabled, false)
	e.SetFlag(flags.SignalsVotes, true)
	require.False(t, e.Base.TracksActivity(alice, pb))
	require.True(t, e.Base.CanAnswerDifficulty(alice.Brief(), pb))
	e.SetFlag(flags.SignalsEnabled, true)

	require.NoError(t, e.Base.SetActivityOptOut(ctx, bob.ID, true))
	bob = load(sudoapitest.Bob)
	require.False(t, e.Base.TracksActivity(bob, pb), "objected")
	require.True(t, e.Base.CanAnswerDifficulty(bob.Brief(), pb), "answers are not activity data")

	for name, u := range map[string]*kilonova.UserFull{"visitor": nil, "editor": load(sudoapitest.Editor), "admin": load(sudoapitest.Admin)} {
		require.False(t, e.Base.TracksActivity(u, pb), name)
		require.False(t, e.Base.CanAnswerDifficulty(u.Brief(), pb), name)
	}
}

// Without a transaction, the objection would be stored while some of the data stays.
func TestSetActivityOptOutIsAtomic(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_optout")
	e.Exec("INSERT INTO problem_views (user_id, problem_id) VALUES ($1, 1)", sudoapitest.Alice)
	e.Exec("INSERT INTO problem_reveals (user_id, problem_id, kind) VALUES ($1, 1, 'tags')", sudoapitest.Alice)
	e.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
		CREATE TRIGGER refuse BEFORE DELETE ON problem_reveals FOR EACH ROW EXECUTE FUNCTION refuse()`)

	require.ErrorContains(t, e.Base.SetActivityOptOut(t.Context(), sudoapitest.Alice, true), "refused")
	require.Zero(t, e.Count("users WHERE activity_opt_out"))
	require.Equal(t, 1, e.Count("problem_views"))
	require.Equal(t, 1, e.Count("problem_reveals"))

	e.Exec("DROP TRIGGER refuse ON problem_reveals")
	require.NoError(t, e.Base.SetActivityOptOut(t.Context(), sudoapitest.Alice, true))
	require.Equal(t, 1, e.Count("users WHERE activity_opt_out"))
	require.Zero(t, e.Count("problem_views"))
	require.Zero(t, e.Count("problem_reveals"))
}

func TestDifficultyComparisons(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_comparisons")
	ctx := t.Context()
	e.SetFlag(flags.SignalsVotes, true)
	pb, err := e.Base.Problem(ctx, sudoapitest.Problem)
	require.NoError(t, err)
	alice := &kilonova.UserBrief{ID: sudoapitest.Alice}
	other := sudoapitest.Other
	e.Submit(alice.ID, sudoapitest.Third, 100)
	e.Submit(alice.ID, other, 100)
	e.Submit(alice.ID, pb.ID, 100)

	q, err := e.Base.DifficultyQuestions(ctx, alice, pb)
	require.NoError(t, err)
	require.Len(t, q.Comparisons, 1, "only the latest solve is asked about")
	require.Equal(t, other, q.Comparisons[0].Versus.ID)
	require.Nil(t, q.Comparisons[0].Answer)

	require.NoError(t, e.Base.AnswerDifficulty(ctx, alice, pb, &other, signals.Harder, nil))
	q, err = e.Base.DifficultyQuestions(ctx, alice, pb)
	require.NoError(t, err)
	require.Len(t, q.Comparisons, 2, "the next question, then the stored comparison")
	require.Equal(t, sudoapitest.Third, q.Comparisons[0].Versus.ID)
	require.Equal(t, signals.Harder, *q.Comparisons[1].Answer)
	require.Nil(t, q.Answer)
}

func TestFoldExpiredSignals(t *testing.T) {
	e := sudoapitest.New(t, "kn_sudoapi_fold")
	now := time.Date(2028, 6, 20, 0, 0, 0, 0, time.UTC) // flags are off, and the job does not care
	due, kept := now.AddDate(0, -11, 0), now.AddDate(0, -5, 0)
	for uid, at := range map[int]time.Time{sudoapitest.Alice: due, sudoapitest.Bob: kept} {
		e.Exec("INSERT INTO problem_views VALUES ($1, 1, $2)", uid, at)
		e.Exec("INSERT INTO problem_reveals VALUES ($1, 1, 'tags', $2)", uid, at)
	}
	e.Exec("INSERT INTO difficulty_votes VALUES (3, 1, NULL, 1, NULL, true, $1)", now.AddDate(-2, 0, 0))
	require.NoError(t, e.Base.FoldExpiredSignals(t.Context(), now))
	require.Equal(t, 1, e.Count("problem_views"))
	require.Equal(t, 1, e.Count("problem_reveals"))
	require.Equal(t, 1, e.Count("difficulty_votes"))
}
