package sudoapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// With no grader connected (it is down, or KN_EVAL_MODE=off) the language
// lookups answer from the compiled-in inventory instead of panicking.
func TestLanguagesWithoutGrader(t *testing.T) {
	s := &BaseAPI{}
	require.Nil(t, s.Language("no-such-language"))
	require.NotNil(t, s.Language("cpp17"))
	require.NotNil(t, s.LanguageFromMOSS(t.Context(), "cc"))
	require.NotEmpty(t, s.GraderLanguages(t.Context()))
	require.Empty(t, s.LanguageVersions(t.Context()))
}
