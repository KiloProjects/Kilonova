package checkers

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

func TestResolveCheckers(t *testing.T) {
	lang := language.Langs["cpp17"].GraderLang()
	job := &customCheckerInput{c: &customChecker{pb: &kilonova.Problem{ID: 1}, filename: "checker.cpp"}, subtestID: 1, testID: 1}
	ai := &aiChecker{pb: &kilonova.Problem{ID: 1}, filename: "checker.py"}

	response := func(out, errOut string) *eval.Box2Response {
		return &eval.Box2Response{ByteFiles: map[string][]byte{"/box/verdict.out": []byte(out), "/box/verdict.err": []byte(errOut)}}
	}
	for name, tc := range map[string]struct {
		task       dispatch.Task[verdict]
		box        *eval.Box2Response
		output     string
		percentage string
	}{
		"standard":          {standardCheckerTask(lang, job), response("0.25", "quarter"), "quarter", "25"},
		"standard garbage":  {standardCheckerTask(lang, job), response("x", ""), "Invalid score", "0"},
		"standard no run":   {standardCheckerTask(lang, job), nil, ErrOut, "0"},
		"legacy":            {legacyCheckerTask(lang, job), response("30 some text", ""), "some text", "30"},
		"legacy no message": {legacyCheckerTask(lang, job), response("30", ""), "No checker message", "30"},
		"legacy newline":    {legacyCheckerTask(lang, job), response("30\n", ""), "No checker message", "30"},
		"legacy nan":        {legacyCheckerTask(lang, job), response("nan bad", ""), "Wrong checker output", "0"},
		"legacy inf":        {legacyCheckerTask(lang, job), response("inf bad", ""), "Wrong checker output", "0"},
		"legacy empty":      {legacyCheckerTask(lang, job), response("", ""), "Wrong checker output", "0"},
		"legacy no file":    {legacyCheckerTask(lang, job), &eval.Box2Response{}, "Invalid checker output", "0"},
		"ai":                {ai.task(1, 1), response("1", "good"), "good", "100"},
		"ai no run":         {ai.task(1, 1), nil, "Couldn't run AI checker", "0"},
	} {
		t.Run(name, func(t *testing.T) {
			var runErr error
			if tc.box == nil {
				runErr = errors.New("grader down")
			}
			got, err := tc.task.Resolve(dispatch.Result{Box: tc.box}, runErr)
			require.NoError(t, err)
			require.Equal(t, tc.output, got.output)
			require.Equal(t, tc.percentage, got.percentage.String())
		})
	}
}

type oneLanguage struct {
	eval.LanguageManager
	lang language.GraderLang
}

func (l oneLanguage) LanguageFromFilename(string) language.GraderLang { return l.lang }

// TestPrepareInterpretedChecker: such a checker has no compile statistics, and a source
// uploaded while an older one was being prepared must replace it.
func TestPrepareInterpretedChecker(t *testing.T) {
	store, err := datastore.New(afero.NewMemMapFs())
	require.NoError(t, err)
	langs := oneLanguage{lang: language.Langs["python3"].GraderLang()}
	uploaded := time.Now().Add(-time.Hour)

	prepare := func(code string, at time.Time) string {
		_, err := NewStandardCustomChecker(nil, langs, store, slog.New(slog.DiscardHandler), &kilonova.Problem{ID: 1}, "checker.py", []byte(code), nil, at).Prepare(t.Context())
		require.NoError(t, err)
		r, err := store.Checkers().Reader("1.bin")
		require.NoError(t, err)
		defer r.Close()
		stored, err := io.ReadAll(r)
		require.NoError(t, err)
		return string(stored)
	}
	require.Equal(t, "old", prepare("old", uploaded))
	require.Equal(t, "old", prepare("not prepared again", uploaded))
	// Uploaded before the old one was done, so its time is in the past by now.
	require.Equal(t, "new", prepare("new", uploaded.Add(time.Minute)))
}
