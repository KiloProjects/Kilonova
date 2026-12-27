package grader

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/shopspring/decimal"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// TestICPCUnevaluatedTest: a test that could not be evaluated must not count as passed.
func TestICPCUnevaluatedTest(t *testing.T) {
	env := sudoapitest.New(t, "grader_icpc")
	env.Exec(`INSERT INTO submissions (id, user_id, problem_id, language, status) VALUES (1, 3, 1, 'cpp17', 'working')`)
	sub, err := env.Base.RawSubmission(env.Ctx(), 1)
	require.NoError(t, err)
	sub.SubmissionType = kilonova.EvalTypeICPC

	sh := &submissionHandler{
		base: env.Base, sub: sub, pb: &kilonova.Problem{ID: 1}, lang: language.Langs["cpp17"].GraderLang(),
		unit: dispatch.New(slog.New(slog.DiscardHandler)).Runner(nil, nil).Admit(),
	}
	// Without a TestID, handleSubTest fails before it reaches the sandbox.
	require.NoError(t, sh.evaluate(env.Ctx(), &checkers.DiffChecker{}, []*kilonova.SubTest{{ID: 1, VisibleID: 4}}))

	sub, err = env.Base.RawSubmission(env.Ctx(), 1)
	require.NoError(t, err)
	require.Equal(t, kilonova.StatusFinished, sub.Status)
	require.True(t, sub.Score.IsZero(), sub.Score)
	require.Equal(t, "test_verdict.internal_error (test_verdict.test_x #4)", *sub.ICPCVerdict)
}

// fakeSched runs a test, named by its input, for the time in took, and remembers what happened.
type fakeSched struct {
	eval.Box3Scheduler
	scratch eval.Scratch
	took    map[string]time.Duration // 5 ms if missing

	mu                   sync.Mutex
	running, maxRunning  int
	started, interrupted []string
}

func (s *fakeSched) RunBox3(ctx context.Context, req *eval.Box3Request, _ int64) (*eval.Box3Response, error) {
	var test string
	for _, f := range req.InputFiles {
		if f.BoxPath == "/box/stdin" {
			r, err := s.scratch.ReadFile(f.Identifier)
			if err != nil {
				return nil, err
			}
			data, _ := io.ReadAll(r)
			r.Close()
			test = string(data)
		}
	}
	s.mu.Lock()
	s.started = append(s.started, test)
	s.running++
	s.maxRunning = max(s.maxRunning, s.running)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.running--; s.mu.Unlock() }()

	select {
	case <-time.After(cmp.Or(s.took[test], 5*time.Millisecond)):
	case <-ctx.Done():
		s.mu.Lock()
		s.interrupted = append(s.interrupted, test)
		s.mu.Unlock()
		return nil, ctx.Err()
	}
	out, err := s.scratch.SaveFile(strings.NewReader(test))
	return &eval.Box3Response{Stats: &eval.RunStats{Time: 0.1, Memory: 100}, Files: map[string]string{"/box/stdout": out}}, err
}

// tableChecker gives each test a fixed percentage, 100 if missing.
type tableChecker struct {
	checkers.Checker
	pcts map[int]int64
}

func (tableChecker) Language() language.GraderLang { return nil }
func (c tableChecker) RunChecker(_ context.Context, _ *dispatch.Chain, _, testID int) (string, decimal.Decimal) {
	pct, ok := c.pcts[testID]
	if !ok {
		pct = 100
	}
	return fmt.Sprintf("translate:v%d", pct), decimal.NewFromInt(pct)
}

type unmarkedLang struct{ language.GraderLang }

func (unmarkedLang) Interruptible() bool { return false }

func TestEvaluate(t *testing.T) {
	env := sudoapitest.New(t, "grader_evaluate")
	old := graderLogger
	graderLogger = slog.New(slog.DiscardHandler)
	t.Cleanup(func() { graderLogger = old })
	marked := language.Langs["cpp17"].GraderLang()
	unmarked := unmarkedLang{marked}

	// Subtask 1 holds tests 1, 2, 5, 6, 7 and subtask 2 holds tests 1, 2, 3, 4, 6, 7; test 8 is in none.
	env.Exec(`INSERT INTO tests (id, problem_id, visible_id, score) SELECT i, 1, i, 12.5 FROM generate_series(1, 8) i;
		INSERT INTO subtasks (id, problem_id, visible_id, score) VALUES (1, 1, 1, 40), (2, 1, 2, 60);
		INSERT INTO subtask_tests (subtask_id, test_id) SELECT 1, unnest(ARRAY[1, 2, 5, 6, 7]) UNION ALL SELECT 2, unnest(ARRAY[1, 2, 3, 4, 6, 7]);
		INSERT INTO tests (id, problem_id, visible_id, score) SELECT 10 + i, 2, i, 25 FROM generate_series(1, 4) i;
		INSERT INTO submissions (id, user_id, problem_id, language, status) VALUES (1, 3, 1, 'cpp17', 'working'), (2, 3, 2, 'cpp17', 'working')`)
	for i := range 20 {
		require.NoError(t, env.Base.DataStore().Tests().WriteFile(strconv.Itoa(i)+".in", strings.NewReader(strconv.Itoa(i))))
	}

	type setup struct {
		sub   int
		off   bool // the problem's switch
		icpc  bool
		lang  language.GraderLang
		slots int
		pcts  map[int]int64
		took  map[string]time.Duration
	}
	// run evaluates a submission and returns the numbers of its skipped tests and the final score.
	run := func(t *testing.T, s setup) (*fakeSched, []int, *kilonova.Submission) {
		t.Helper()
		env.Exec("UPDATE problems SET console_input = true, skip_failed_subtasks = $1", !s.off)
		require.NoError(t, env.Base.ResetSubmission(env.Ctx(), s.sub))
		require.NoError(t, env.Base.UpdateSubmission(env.Ctx(), s.sub, workingUpdate))
		sub, err := env.Base.RawSubmission(env.Ctx(), s.sub)
		require.NoError(t, err)
		if s.icpc {
			sub.SubmissionType = kilonova.EvalTypeICPC
		}
		pb, err := env.Base.Problem(env.Ctx(), sub.ProblemID)
		require.NoError(t, err)
		subTests, err := env.Base.SubTests(env.Ctx(), sub.ID)
		require.NoError(t, err)
		require.NoError(t, env.Base.DataStore().Compilations().WriteFile(fmt.Sprintf("%d.bin", sub.ID), strings.NewReader("")))

		sc := scratch.New(afero.NewMemMapFs())
		sched := &fakeSched{scratch: sc, took: s.took}
		d := dispatch.New(graderLogger, dispatch.NewExecutor(sched, sc, dispatch.Cost{Slots: s.slots, MemoryKB: 1 << 30}))
		sh := &submissionHandler{base: env.Base, unit: d.Runner(env.Base.DataStore(), nil).Admit(), pb: pb, sub: sub, lang: s.lang}
		require.NoError(t, sh.evaluate(env.Ctx(), tableChecker{pcts: s.pcts}, subTests))
		require.Eventually(t, func() bool { // interrupted runs end on their own time
			sched.mu.Lock()
			defer sched.mu.Unlock()
			return sched.running == 0
		}, 5*time.Second, time.Millisecond)
		sched.mu.Lock()
		defer sched.mu.Unlock()

		sub, err = env.Base.RawSubmission(env.Ctx(), s.sub)
		require.NoError(t, err)
		require.Equal(t, kilonova.StatusFinished, sub.Status)
		subTests, err = env.Base.SubTests(env.Ctx(), sub.ID)
		require.NoError(t, err)
		var skipped []int
		for _, st := range subTests {
			require.True(t, st.Done, st.VisibleID)
			if st.Skipped {
				skipped = append(skipped, st.VisibleID)
				require.Equal(t, skippedVerdict, st.Verdict)
				require.Zero(t, st.Time)
				require.Zero(t, st.Memory)
				require.True(t, st.Percentage.IsZero())
				continue
			}
			pct, ok := s.pcts[*st.TestID]
			if !ok {
				pct = 100
			}
			require.True(t, st.Percentage.Equal(decimal.NewFromInt(pct)), "test %d: %s", st.VisibleID, st.Percentage)
			require.Equal(t, fmt.Sprintf("translate:v%d", pct), st.Verdict)
			require.Equal(t, 100, st.Memory)
		}
		return sched, skipped, sub
	}

	slowFirst := map[string]time.Duration{"1": 100 * time.Millisecond} // so the others finish before it
	for name, tc := range map[string]struct {
		pcts    map[int]int64
		skipped []int
		score   int64
	}{
		"accepted":           {nil, []int{8}, 100},
		"one subtask fails":  {map[int]int64{5: 0}, []int{8}, 60},
		"both subtasks fail": {map[int]int64{3: 0, 5: 0}, []int{4, 6, 7, 8}, 0},
		"first test fails":   {map[int]int64{1: 0}, []int{2, 3, 4, 5, 6, 7, 8}, 0},
		"partial":            {map[int]int64{3: 50}, []int{8}, 70},
	} {
		t.Run(name, func(t *testing.T) {
			_, skipped, sub := run(t, setup{sub: 1, off: true, lang: marked, slots: 8, pcts: tc.pcts})
			require.Empty(t, skipped, "the switch is off")
			require.True(t, sub.Score.Equal(decimal.NewFromInt(tc.score)), sub.Score)

			for _, s := range []setup{
				{lang: marked, slots: 1}, {lang: marked, slots: 8, took: slowFirst},
				{lang: unmarked, slots: 1}, {lang: unmarked, slots: 8, took: slowFirst},
			} {
				s.sub, s.pcts = 1, tc.pcts
				sched, skipped, sub := run(t, s)
				require.Equal(t, tc.skipped, skipped)
				require.True(t, sub.Score.Equal(decimal.NewFromInt(tc.score)), sub.Score)
				require.NotContains(t, sched.started, "8")
				if s.lang == unmarked {
					require.LessOrEqual(t, sched.maxRunning, 2, "at most the first unfinished test of each subtask")
					require.Empty(t, sched.interrupted)
				} else if s.slots == 8 {
					require.Equal(t, 7, sched.maxRunning, "it speculates on every other test")
				}
			}
		})
	}

	t.Run("running speculative tests are interrupted", func(t *testing.T) {
		took := map[string]time.Duration{"1": 50 * time.Millisecond}
		for i := 2; i <= 7; i++ {
			took[strconv.Itoa(i)] = time.Minute
		}
		start := time.Now()
		sched, _, _ := run(t, setup{sub: 1, lang: marked, slots: 8, pcts: map[int]int64{1: 0}, took: took})
		require.Less(t, time.Since(start), 30*time.Second)
		require.Equal(t, []string{"2", "3", "4", "5", "6", "7"}, slices.Sorted(slices.Values(sched.interrupted)))
	})

	t.Run("no subtasks", func(t *testing.T) {
		_, skipped, sub := run(t, setup{sub: 2, lang: marked, slots: 2, pcts: map[int]int64{11: 0}})
		require.Empty(t, skipped)
		require.True(t, sub.Score.Equal(decimal.NewFromInt(75)), sub.Score)
	})

	t.Run("ICPC", func(t *testing.T) {
		pcts := map[int]int64{12: 40, 14: 0}
		for _, s := range []setup{{lang: marked, slots: 8, took: map[string]time.Duration{"11": 50 * time.Millisecond}}, {lang: unmarked, slots: 8}} {
			s.sub, s.icpc, s.pcts = 2, true, pcts
			sched, skipped, sub := run(t, s)
			require.Equal(t, []int{3, 4}, skipped)
			require.True(t, sub.Score.IsZero())
			require.Equal(t, "test_verdict.v40 (test_verdict.test_x #2)", *sub.ICPCVerdict)
			if s.lang == unmarked {
				require.Equal(t, []string{"11", "12"}, sched.started, "one at a time, as before")
			}
			s.pcts = nil
			_, skipped, sub = run(t, s)
			require.Empty(t, skipped)
			require.True(t, sub.Score.Equal(decimal.NewFromInt(100)))
			require.Equal(t, acceptedVerdict, *sub.ICPCVerdict)
		}
	})
}
