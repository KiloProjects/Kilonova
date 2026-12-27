package grader

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/shopspring/decimal"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// timedSched reports a fixed running time and checks that no box is limited by its quota.
// It runs on the dispatcher's goroutine, where require would hang the test instead of failing it.
type timedSched struct {
	eval.Box3Scheduler
	t       *testing.T
	scratch eval.Scratch
	time    float64
}

func (s *timedSched) RunBox3(_ context.Context, req *eval.Box3Request, mem int64) (*eval.Box3Response, error) {
	assert.LessOrEqual(s.t, int64(req.RunConfig.MemoryLimit), mem)
	out, err := s.scratch.SaveFile(strings.NewReader("out"))
	return &eval.Box3Response{Stats: &eval.RunStats{Time: s.time}, Files: map[string]string{"/box/stdout": out}}, err
}

func (s *timedSched) RunMultibox3(_ context.Context, req *eval.Multibox3Request, _, userMem int64) (*eval.Box3Response, []*eval.RunStats, error) {
	assert.LessOrEqual(s.t, int64(req.UserSandboxConfigs[0].RunConfig.MemoryLimit), userMem)
	out, err := s.scratch.SaveFile(strings.NewReader("1"))
	return &eval.Box3Response{Stats: &eval.RunStats{}, Files: map[string]string{"/box/verdict.out": out}}, []*eval.RunStats{{Time: s.time}}, err
}

type acceptingChecker struct{ checkers.Checker }

func (acceptingChecker) RunChecker(context.Context, *dispatch.Chain, int, int) (string, decimal.Decimal) {
	return checkers.CorrectOut, decimal.NewFromInt(100)
}
func (acceptingChecker) Language() language.GraderLang { return language.Langs["cpp17"].GraderLang() }
func (acceptingChecker) CodeFilename() string          { return "manager.cpp" }

// TestLanguageLimits: a language's extended limits decide the verdict, not the problem's plain ones.
func TestLanguageLimits(t *testing.T) {
	old := graderLogger
	graderLogger = slog.New(slog.DiscardHandler)
	t.Cleanup(func() { graderLogger = old })

	store, err := datastore.New(afero.NewMemMapFs())
	require.NoError(t, err)
	require.NoError(t, store.Tests().WriteFile("1.in", strings.NewReader("")))
	require.NoError(t, store.Compilations().WriteFile("1.bin", strings.NewReader("")))
	require.NoError(t, store.Checkers().WriteFile("1.bin", strings.NewReader("")))

	for name, tc := range map[string]struct {
		lang     string
		time     float64
		wantTime float64
		timeout  bool
	}{
		"julia within its extended limit": {"julia", 1.5, 1.5, false},
		"julia over it":                   {"julia", 2.5, 2, true},
		"c++ has no extension":            {"cpp17", 1.5, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			sc := scratch.New(afero.NewMemMapFs())
			d := dispatch.New(graderLogger, dispatch.NewExecutor(&timedSched{t: t, scratch: sc, time: tc.time}, sc, dispatch.Cost{Slots: 2, MemoryKB: 1 << 21}))
			sh := &submissionHandler{
				unit: d.Runner(store, nil).Admit(),
				sub:  &kilonova.Submission{ID: 1},
				pb:   &kilonova.Problem{ID: 1, TimeLimit: 1, MemoryLimit: 64 * 1024, ConsoleInput: true, CommunicationProcesses: 1},
				lang: language.Langs[tc.lang].GraderLang(),
			}
			subTest := &kilonova.SubTest{ID: 1, TestID: new(1)}

			batch, err := sh.handleBatchSubTest(t.Context(), sh.unit.Chain(dispatch.Needed), acceptingChecker{}, subTest)
			require.NoError(t, err)
			comm, err := sh.handleCommunicationSubTest(t.Context(), sh.unit.Chain(dispatch.Needed), acceptingChecker{}, subTest)
			require.NoError(t, err)
			for _, out := range []*subtestOutput{batch, comm} {
				require.Equal(t, tc.wantTime, out.Time)
				require.Equal(t, tc.timeout, out.Comments == "translate:timeout", out.Comments)
			}
		})
	}
}
