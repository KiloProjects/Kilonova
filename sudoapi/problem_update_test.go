package sudoapi_test

import (
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

func TestTestNameIsAFileName(t *testing.T) {
	e := sudoapitest.New(t, "sudoapi_test_name")
	set := func(name string) error {
		return e.Base.UpdateProblem(e.Ctx(), sudoapitest.Problem, kilonova.ProblemUpdate{TestName: &name}, nil)
	}
	for _, name := range []string{"../../3/box/correct", "a/b", `a\b`, "a\x00"} {
		require.Equal(t, 400, kilonova.ErrorCode(set(name)), name)
	}
	require.Equal(t, 1, e.Count("problems WHERE id = 1 AND test_name = 'sum'"))
	require.NoError(t, set("suma nouă.v2"))
}

// TestSourceSizeLimit: an exempt user, and Lean, have more room.
func TestSourceSizeLimit(t *testing.T) {
	e := sudoapitest.New(t, "sudoapi_source_size")
	problem, err := e.Base.Problem(e.Ctx(), sudoapitest.Problem)
	require.NoError(t, err)
	problem.SourceSize = 10
	submit := func(lang string, size int) error {
		author, err := e.Base.UserFull(e.Ctx(), sudoapitest.Alice)
		require.NoError(t, err)
		_, err = e.Base.CreateSubmission(e.Ctx(), author, problem, make([]byte, size), "", language.Langs[lang].Lang(), nil, true, nil, "")
		return err
	}
	require.ErrorContains(t, submit("cpp17", 11), "exceeds 10")
	require.ErrorContains(t, submit("lean", 101), "exceeds 100")
	require.NoError(t, flags.SourceSizeWhitelist.Update(e.Ctx(), []string{"ALICE"}))
	if err := submit("cpp17", 11); err != nil {
		require.NotContains(t, err.Error(), "exceeds")
	}
}
