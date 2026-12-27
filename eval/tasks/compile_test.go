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

func TestProgram(t *testing.T) {
	cpp, c, pascal := language.Langs["cpp20"].GraderLang(), language.Langs["c"].GraderLang(), language.Langs["pascal"].GraderLang()
	program := &Program{Lang: cpp, Filename: "main.cpp", Source: []byte("source")}
	require.True(t, program.AddGrader(language.Langs["cpp17"].GraderLang(), "dir/stub.cpp17", []byte("stub")))
	require.True(t, program.AddGrader(c, "lib.c", []byte("lib")))
	require.False(t, program.AddGrader(pascal, "stub.pas", nil))
	require.False(t, program.AddGrader(nil, "notes.txt", nil))
	program.AddHeader("stub.h", []byte("header"))
	req := program.CompileRequest(nil, nil)
	require.Equal(t, map[string][]byte{"/box/main.cpp": []byte("source"), "/box/stub.cpp": []byte("stub"), "/box/lib.c": []byte("lib")}, req.CodeFiles)
	require.Equal(t, map[string][]byte{"/box/stub.h": []byte("header")}, req.HeaderFiles)

	// fpc compiles one file, which includes the others.
	program = &Program{Lang: pascal, Filename: "main.pas", Source: []byte("source")}
	require.Contains(t, program.CompileRequest(nil, nil).CodeFiles, "/box/main.pas")
	require.True(t, program.AddGrader(pascal, "stub.pas", []byte("stub")))
	req = program.CompileRequest(nil, nil)
	require.Equal(t, map[string][]byte{"/box/stub.pas": []byte("stub")}, req.CodeFiles)
	require.Equal(t, map[string][]byte{"/box/main.pas": []byte("source")}, req.HeaderFiles)

	// Unless the source is the program itself, and the others are its units.
	program.Standalone = true
	req = program.CompileRequest(nil, nil)
	require.Equal(t, map[string][]byte{"/box/main.pas": []byte("source")}, req.CodeFiles)
	require.Equal(t, map[string][]byte{"/box/stub.pas": []byte("stub")}, req.HeaderFiles)
}

// TestMainFileComesFirst: Go and Java name the program after the first file.
func TestMainFileComesFirst(t *testing.T) {
	command := func(p *Program) []string {
		return compileTask(t.Context(), p.CompileRequest(&eval.BucketFile{}, nil)).Request.Box.Command
	}
	golang, java := language.Langs["golang"].GraderLang(), language.Langs["java"].GraderLang()
	for range 20 { // the files are in a map
		p := &Program{Lang: golang, Filename: "main.go", Source: []byte("x")}
		p.AddGrader(golang, "a.go", nil)
		p.AddGrader(golang, "z.go", nil)
		require.Equal(t, []string{"/usr/bin/go", "build", "/box/main.go", "/box/a.go", "/box/z.go"}, command(p))

		p = &Program{Lang: java, Filename: "Solution.java", Source: []byte("class Solution {}")}
		p.AddGrader(java, "Helper.java", []byte("class Helper {}"))
		require.Equal(t, "Solution", command(p)[3])
		p.AddGrader(java, "Grader.java", []byte("class Grader { public static void main(String[] a) {} }"))
		require.Equal(t, "Grader", command(p)[3], "a problem's grader runs the solution")
		p.Standalone = true
		require.Equal(t, "Solution", command(p)[3])
	}
}
