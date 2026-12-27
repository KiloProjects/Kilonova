package signals

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTracked(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	assert.True(t, Tracked(true, true, false, no))
	assert.False(t, Tracked(false, true, false, no), "collection disabled")
	assert.False(t, Tracked(true, false, false, no), "logged out")
	assert.False(t, Tracked(true, true, true, no), "objected")
	assert.False(t, Tracked(true, true, false, yes), "editor")
}

func TestClampFocus(t *testing.T) {
	for name, tc := range map[string]struct {
		reported  int
		sinceLast time.Duration
		want      int
	}{
		"normal":                       {60, time.Minute, 60},
		"inflated":                     {86400, time.Hour, 120},
		"second tab two seconds later": {60, 2 * time.Second, 4},
		"negative":                     {-5, time.Minute, 0},
	} {
		assert.Equal(t, tc.want, ClampFocus(tc.reported, tc.sinceLast), name)
	}
}

func TestRetentionCutoff(t *testing.T) {
	require.Equal(t, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), RetentionCutoff(time.Date(2027, 12, 3, 15, 0, 0, 0, time.UTC)))

	// What survives a run was recorded at the cutoff or later, so the cutoff itself is the
	// oldest signal possible; it must be under eleven months old whenever the job runs.
	for month := time.January; month <= time.December; month++ {
		for _, day := range []time.Time{
			time.Date(2027, month, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2027, month, 15, 12, 0, 0, 0, time.UTC),
			time.Date(2027, month+1, 0, 23, 59, 59, 0, time.UTC), // last day of month
		} {
			assert.True(t, day.Before(RetentionCutoff(day).AddDate(0, 11, 0)), "run on %s", day)
		}
	}
}

func TestNewExport(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	e := NewExport([]View{{ProblemID: 1, FirstViewedAt: at, FocusedSeconds: 9}},
		[]Reveal{{ProblemID: 1, Kind: KindTags}, {ProblemID: 2, Kind: KindSolution}},
		[]Vote{{ProblemID: 1, Answer: Harder}})
	require.Len(t, e.Problems, 2)
	require.Equal(t, at, *e.Problems[0].FirstViewedAt)
	require.Len(t, e.Problems[0].Reveals, 1)
	require.Nil(t, e.Problems[1].FirstViewedAt, "a reveal without a view")
	require.Len(t, e.Answers, 1)
}

// Users download this file, so its shape is a promise: absent values are null.
func TestExportJSON(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := json.Marshal(NewExport(nil, nil, []Vote{
		{ProblemID: 1, Answer: Harder, CreatedAt: at},
		{ProblemID: 1, VersusProblemID: opt.Some(2), UsedHelp: opt.Some(false), Solved: true, CreatedAt: at},
	}))
	require.NoError(t, err)
	require.Equal(t, `{"problems":[],"difficulty_answers":[`+
		`{"problem_id":1,"versus_problem_id":null,"answer":1,"used_help":null,"solved":false,"created_at":"2027-01-01T00:00:00Z"},`+
		`{"problem_id":1,"versus_problem_id":2,"answer":0,"used_help":false,"solved":true,"created_at":"2027-01-01T00:00:00Z"}]}`, string(got))
}
