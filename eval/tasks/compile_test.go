package tasks

import (
	"errors"
	"testing"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/stretchr/testify/require"
)

// TestCompileEnvironment: compilers see PATH and the language's build
// variables, never the environment of the platform or grader process, and have
// no network.
func TestCompileEnvironment(t *testing.T) {
	for _, name := range []string{"cpp17", "golang"} {
		t.Run(name, func(t *testing.T) {
			lang := language.Langs[name].GraderLang()
			task := compileTask(t.Context(), &CompileRequest{
				File:      &eval.BucketFile{Bucket: datastore.BucketTypeCompiles, Filename: "1.bin"},
				CodeFiles: map[string][]byte{lang.SourceName(""): nil},
				Lang:      lang,
			})

			conf := task.Request.Box.RunConfig
			require.EqualValues(t, conf.MemoryLimit, task.Request.MemQuota)
			require.False(t, conf.InheritEnv)
			require.False(t, conf.EnableInternet)
			require.Equal(t, []string{"PATH"}, conf.EnvToInherit)
			require.Equal(t, lang.BuildEnv(), conf.EnvToSet)
			require.Equal(t, name == "golang", conf.AllowINode)
		})
	}
}

func TestResolveCompile(t *testing.T) {
	lang := language.Langs["cpp17"].GraderLang()
	binary := lang.CompiledName("")
	resolve := compileTask(t.Context(), &CompileRequest{File: &eval.BucketFile{Filename: "1.bin"}, Lang: lang}).Resolve
	output := map[string][]byte{outputPath: []byte("message")}

	for name, tc := range map[string]struct {
		box  *eval.Box2Response
		err  error
		want CompileResponse
	}{
		"success":        {&eval.Box2Response{Stats: &eval.RunStats{}, ByteFiles: output, BucketFiles: []string{binary}}, nil, CompileResponse{Success: true, Output: "message"}},
		"compile error":  {&eval.Box2Response{Stats: &eval.RunStats{ExitCode: 1, Status: "RE"}, ByteFiles: output}, nil, CompileResponse{Output: "message"}},
		"no binary":      {&eval.Box2Response{Stats: &eval.RunStats{}}, nil, CompileResponse{Other: "Could not save compilation output"}},
		"executor error": {nil, errors.New("grader down"), CompileResponse{Output: "Internal runner error"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolve(dispatch.Result{Box: tc.box}, tc.err)
			require.NoError(t, err)
			got.Stats = nil
			require.Equal(t, tc.want, *got)
		})
	}
}

func TestResolveVersion(t *testing.T) {
	resolve := VersionTask(language.Langs["python3"].GraderLang()).Resolve
	got, err := resolve(dispatch.Result{Box: &eval.Box2Response{ByteFiles: map[string][]byte{"/box/version.out": []byte("Python 3.14.0\n")}}}, nil)
	require.NoError(t, err)
	require.Contains(t, got, "3.14.0")
	got, err = resolve(dispatch.Result{Box: &eval.Box2Response{}}, nil)
	require.NoError(t, err)
	require.Equal(t, "???", got)
	_, err = resolve(dispatch.Result{}, errors.New("grader down"))
	require.Error(t, err)
}
