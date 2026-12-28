package tasks_test

import (
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/box"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scheduler"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// firstTestBox keeps clear of the box IDs of a grader running on the same host.
const firstTestBox = 900

// The tests in this file need root and isolate, and each language its toolchain.
// To run them in the grader image:
//
//	CGO_ENABLED=0 GOOS=linux go test -c -o tasks.test ./eval/tasks
//	docker run --rm --privileged --cgroupns=host -v "$PWD/tasks.test:/tasks.test:ro" \
//	  --entrypoint /tasks.test kilonova-grader -test.v -test.run Sandbox
type sandbox struct {
	unit  *dispatch.Unit
	langs eval.LanguageManager
	store *datastore.Manager
	slots int
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	return newSandboxSlots(t, 1)
}

func newSandboxSlots(t *testing.T, slots int) *sandbox {
	t.Helper()
	config.Eval.EnsureCGKeeper = os.Getenv("KN_SANDBOX_ENSURE_CG_KEEPER") == "true"
	config.SetLogToFile(false) // or the scheduler writes logs/ into the working directory
	probe, err := box.New(t.Context(), firstTestBox, 0, slog.Default())
	if err != nil {
		t.Skipf("isolate is not usable: %v", err)
	}
	require.NoError(t, probe.Close())

	store, err := datastore.New(afero.NewBasePathFs(afero.NewOsFs(), t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, store.Tests().WriteFile("1.in", strings.NewReader("")))

	sc := scratch.New(afero.NewBasePathFs(afero.NewOsFs(), t.TempDir()))
	capacity := dispatch.Cost{Slots: slots, MemoryKB: 2 * 1024 * 1024}
	sched, err := scheduler.New(firstTestBox, capacity.Slots, capacity.MemoryKB, slog.Default(), sc, box.New)
	require.NoError(t, err)
	runner := dispatch.New(slog.Default(), dispatch.NewExecutor(sched, sc, capacity)).Runner(store, nil)
	return &sandbox{runner.Admit(), scheduler.NewLanguageManager(t.Context(), runner, slog.Default()), store, slots}
}

// compile stores the program built from code and returns where.
func (s *sandbox) compile(t *testing.T, lang language.GraderLang, code, name string) *eval.BucketFile {
	t.Helper()
	binary, compiled := s.tryCompile(t, lang, code, name)
	require.True(t, compiled.Success, "%s\n%s", compiled.Output, compiled.Other)
	return binary
}

func (s *sandbox) tryCompile(t *testing.T, lang language.GraderLang, code, name string) (*eval.BucketFile, *tasks.CompileResponse) {
	t.Helper()
	binary := &eval.BucketFile{Bucket: datastore.BucketTypeCompiles, Filename: name + ".bin", Mode: 0777}
	filename := lang.DefaultFilename()
	compiled, err := tasks.Compile(t.Context(), s.unit, &tasks.CompileRequest{
		File:             binary,
		CodeFiles:        map[string][]byte{lang.SourceName(filename): []byte(code)},
		Lang:             lang,
		Store:            s.store,
		OriginalFilename: filename,
	}, slog.Default())
	require.NoError(t, err)
	return binary, compiled
}

// compileAndRun returns the compiler output and, if it compiled, the program's output.
func (s *sandbox) compileAndRun(t *testing.T, lang language.GraderLang, code string) (*tasks.CompileResponse, string) {
	t.Helper()
	filename := lang.DefaultFilename()
	binary, compiled := s.tryCompile(t, lang, code, lang.InternalName())
	if !compiled.Success {
		return compiled, ""
	}

	resp, err := s.unit.Submit(t.Context(), dispatch.Needed, tasks.BatchTask(t.Context(), 0, &tasks.BatchRequest{
		InputName: "stdin", OutputName: "stdout",
		MemoryLimit: 512 * 1024, TimeLimit: 10,
		CodeFilename: filename, Lang: lang, ExecFile: binary,
		InputFile:  &eval.BucketFile{Bucket: datastore.BucketTypeTests, Filename: "1.in", Mode: 0666},
		OutputFile: &eval.BucketFile{Bucket: datastore.BucketTypeSubtests, Filename: lang.InternalName(), Mode: 0666},
	}, slog.Default())).Wait(t.Context())
	require.NoError(t, err)
	require.Empty(t, resp.Comments)
	r, err := s.store.Subtests().Reader(lang.InternalName())
	require.NoError(t, err)
	defer r.Close()
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	return compiled, strings.TrimSpace(string(out))
}

// TestSandboxCompileEveryLanguage: the restricted environment is enough for
// every toolchain of this host. The programs use their standard library, which
// is what a toolchain without its variables fails to find.
func TestSandboxCompileEveryLanguage(t *testing.T) {
	const cpp = "#include <bits/stdc++.h>\nint main() { std::cout << std::string(\"ok\") << std::endl; }\n"
	programs := map[string]string{
		"c":     "#include <stdio.h>\n#include <math.h>\nint main(void) { puts(sqrt(4.0) == 2.0 ? \"ok\" : \"bad\"); }\n",
		"cpp11": cpp, "cpp14": cpp, "cpp17": cpp, "cpp20": cpp, "cpp23": cpp,
		"pascal": "uses SysUtils, Math;\nbegin\n  writeln(LowerCase('OK'));\nend.\n",
		"golang": "package main\n\nimport (\n\t\"fmt\"\n\t\"sort\"\n)\n\nfunc main() { sort.Ints(nil); fmt.Println(\"ok\") }\n",
		// The locale decides whether a program can read and print non-ASCII text.
		"haskell": "import qualified Data.Map as M\nimport GHC.IO.Encoding\nmain = do\n  e <- getLocaleEncoding\n  putStrLn (M.findWithDefault (show e) \"UTF-8\" (M.fromList [(show e, \"ok\")]))\n",
		"java":    "import java.util.*;\npublic class Main { public static void main(String[] a) { System.out.println(new ArrayList<>(List.of(\"ok\")).get(0)); } }\n",
		"kotlin":  "fun main() { println(listOf(\"ok\").first()) }\n",
		"lean":    "import Std\ndef main : IO Unit := IO.println \"ok\"\n",
		"nasm":    "global main\nextern puts\nsection .data\nmsg: db \"ok\", 0\nsection .text\nmain:\n  sub rsp, 8\n  mov rdi, msg\n  call puts\n  xor eax, eax\n  add rsp, 8\n  ret\n",
		"nodejs":  "console.log(require('path').basename('/x/ok'));\n",
		"php":     "<?php echo strtolower('OK'), \"\\n\";\n",
		"rust":    "use std::collections::BTreeMap;\nfn main() { let m = BTreeMap::from([(1, \"ok\")]); println!(\"{}\", m[&1]); }\n",
	}

	s := newSandbox(t)
	for name, lang := range s.langs.Languages() {
		if !lang.Compiled() {
			continue // only copied, no compiler runs
		}
		t.Run(name, func(t *testing.T) {
			code, ok := programs[name]
			require.True(t, ok, "no test program for this language")
			compiled, out := s.compileAndRun(t, lang, code)
			require.True(t, compiled.Success, "%s\n%s", compiled.Output, compiled.Other)
			require.Equal(t, "ok", out)
		})
	}

	// A communication problem's manager is prepared the same way as a checker.
	for i, helper := range []struct{ name, code string }{
		{"checker", "#include \"testlib.h\"\nint main(int argc, char* argv[]) { registerTestlibCmd(argc, argv); quitf(_ok, \"ok\"); }\n"},
		{"manager", "#include <cstdio>\n#include <fstream>\nint main(int argc, char** argv) { std::ofstream out(argv[1]); fprintf(stderr, \"ok\\n\"); puts(\"1.0\"); }\n"},
	} {
		t.Run(helper.name, func(t *testing.T) {
			if s.langs.Language("cpp17") == nil {
				t.Skip("no C++ toolchain")
			}
			info, err := checkers.NewStandardCustomChecker(s.unit, s.langs, s.store, slog.Default(),
				&kilonova.Problem{ID: i + 1}, helper.name+".cpp", []byte(helper.code), nil, time.Now()).Prepare(t.Context())
			require.NoError(t, err, info)
			_, err = s.store.Checkers().Modtime(strconv.Itoa(i+1) + ".bin")
			require.NoError(t, err)
		})
	}
}

// TestSandboxCompilerCannotReadProcessEnvironment uses the two languages that
// read environment variables at compile time by design.
func TestSandboxCompilerCannotReadProcessEnvironment(t *testing.T) {
	const marker = "value-only-the-grader-knows"
	t.Setenv("KN_TEST_MARKER", marker)
	s := newSandbox(t)

	for _, tc := range []struct{ name, lang, code, want string }{
		{"pascal include", "pascal", "begin\n  writeln('[', {$I %KN_TEST_MARKER%}, ']');\nend.\n", "[]"},
		{"rust option_env", "rust", "fn main() { println!(\"[{}]\", option_env!(\"KN_TEST_MARKER\").unwrap_or(\"\")); }\n", "[]"},
		{"rust env", "rust", "fn main() { println!(\"[{}]\", env!(\"KN_TEST_MARKER\")); }\n", ""}, // does not compile
	} {
		t.Run(tc.name, func(t *testing.T) {
			lang := s.langs.Language(tc.lang)
			if lang == nil {
				t.Skipf("no %s toolchain", tc.lang)
			}
			compiled, out := s.compileAndRun(t, lang, tc.code)
			require.NotContains(t, compiled.Output, marker)
			require.Equal(t, tc.want, out)
			require.Equal(t, tc.want != "", compiled.Success, compiled.Output)
		})
	}
}
