package grader

import (
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/sudoapi/sudoapitest"
	"github.com/stretchr/testify/require"
)

// TestICPCUnevaluatedTest: a test that could not be evaluated must not count as passed.
func TestICPCUnevaluatedTest(t *testing.T) {
	env := sudoapitest.New(t, "grader_icpc")
	env.Exec(`INSERT INTO submissions (id, user_id, problem_id, language, status) VALUES (1, 3, 1, 'cpp17', 'working')`)
	sub, err := env.Base.RawSubmission(env.Ctx(), 1)
	require.NoError(t, err)
	sub.SubmissionType = kilonova.EvalTypeICPC

	sh := &submissionHandler{base: env.Base, sub: sub, pb: &kilonova.Problem{ID: 1}}
	// Without a TestID, handleSubTest fails before it reaches the sandbox.
	require.NoError(t, sh.handleICPCSubmission(env.Ctx(), nil, []*kilonova.SubTest{{ID: 1, VisibleID: 4}}))

	sub, err = env.Base.RawSubmission(env.Ctx(), 1)
	require.NoError(t, err)
	require.Equal(t, kilonova.StatusFinished, sub.Status)
	require.True(t, sub.Score.IsZero(), sub.Score)
	require.Equal(t, "test_verdict.internal_error (test_verdict.test_x #4)", *sub.ICPCVerdict)
}
