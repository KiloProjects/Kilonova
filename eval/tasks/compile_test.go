package tasks

import (
	"context"
	"log/slog"
	"testing"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/stretchr/testify/require"
)

// captureScheduler records the request and pretends the compiler succeeded.
type captureScheduler struct {
	eval.BoxScheduler
	req *eval.Box2Request
}

func (s *captureScheduler) RunBox2(_ context.Context, req *eval.Box2Request, _ int64) (*eval.Box2Response, error) {
	s.req = req
	return &eval.Box2Response{Stats: &eval.RunStats{}}, nil
}

// TestCompileEnvironment: compilers see PATH and the language's build
// variables, never the environment of the platform or grader process, and have
// no network.
func TestCompileEnvironment(t *testing.T) {
	for _, name := range []string{"cpp17", "golang"} {
		t.Run(name, func(t *testing.T) {
			lang := language.Langs[name].GraderLang()
			sched := &captureScheduler{}
			_, err := CompileTask(t.Context(), sched, &CompileRequest{
				File:      &eval.BucketFile{Bucket: datastore.BucketTypeCompiles, Filename: "1.bin"},
				CodeFiles: map[string][]byte{lang.SourceName(""): nil},
				Lang:      lang,
			}, slog.New(slog.DiscardHandler))
			require.NoError(t, err)

			conf := sched.req.RunConfig
			require.False(t, conf.InheritEnv)
			require.False(t, conf.EnableInternet)
			require.Equal(t, []string{"PATH"}, conf.EnvToInherit)
			require.Equal(t, lang.BuildEnv(), conf.EnvToSet)
			require.Equal(t, name == "golang", conf.AllowINode)
		})
	}
}
