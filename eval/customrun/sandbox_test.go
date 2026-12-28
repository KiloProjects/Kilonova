package customrun

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval/box"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/scheduler"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// firstTestBox keeps clear of a grader running on the same host, and of the tests of eval/tasks.
const firstTestBox = 950

// TestSandbox needs root and isolate; see eval/tasks/compile_sandbox_test.go for how to run it.
func TestSandbox(t *testing.T) {
	config.Eval.EnsureCGKeeper = os.Getenv("KN_SANDBOX_ENSURE_CG_KEEPER") == "true"
	config.SetLogToFile(false) // or the scheduler writes logs/ into the working directory
	probe, err := box.New(t.Context(), firstTestBox, 0, slog.Default())
	if err != nil {
		t.Skipf("isolate is not usable: %v", err)
	}
	require.NoError(t, probe.Close())

	store, err := datastore.New(afero.NewBasePathFs(afero.NewOsFs(), t.TempDir()))
	require.NoError(t, err)
	sc := scratch.New(afero.NewBasePathFs(afero.NewOsFs(), t.TempDir()))
	capacity := dispatch.Cost{Slots: 4, MemoryKB: 4 * 1024 * 1024}
	sched, err := scheduler.New(firstTestBox, capacity.Slots, capacity.MemoryKB, slog.Default(), sc, box.New)
	require.NoError(t, err)
	runner := dispatch.New(slog.Default(), dispatch.NewExecutor(sched, sc, capacity)).Runner(store, nil)
	langs := scheduler.NewLanguageManager(t.Context(), runner, slog.Default())
	service := New(t.Context(), runner, store, slog.Default(), func() int { return 4 })

	start := func(t *testing.T, spec *Spec) string {
		t.Helper()
		id, err := service.Create(&Job{
			Spec: spec, UserID: 1, Exempt: true, Deadline: 2 * time.Minute,
			Limits: Limits{SourceSize: 1 << 20, InputSize: 1 << 20, Inputs: 10, Standalone: &StandaloneLimits{TimeLimit: 20, MemoryLimit: 1 << 20}},
		})
		require.NoError(t, err)
		return id
	}
	wait := func(t *testing.T, id string, done func(State) bool) (view *Execution) {
		t.Helper()
		require.Eventually(t, func() bool {
			view, err = service.Get(id, 1, false)
			require.NoError(t, err)
			return done(view.State)
		}, 2*time.Minute, 5*time.Millisecond)
		return view
	}
	run := func(t *testing.T, spec *Spec) *Execution {
		t.Helper()
		return wait(t, start(t, spec), State.Final)
	}
	program := func(t *testing.T, lang, source string, inputs ...string) *Spec {
		t.Helper()
		l := langs.Language(lang)
		if l == nil {
			t.Skipf("no %s toolchain", lang)
		}
		spec := &Spec{
			Program:   &tasks.Program{Lang: l, Filename: l.DefaultFilename(), Source: []byte(source)},
			TimeLimit: 1, MemoryLimit: 256 * 1024, FileSizeLimit: 64, InputName: "stdin", OutputName: "stdout",
		}
		for _, input := range inputs {
			spec.Inputs = append(spec.Inputs, []byte(input))
		}
		return spec
	}

	const include = "#include <bits/stdc++.h>\nusing namespace std;\n"
	for name, tc := range map[string]struct {
		main    string
		verdict Verdict
		check   func(t *testing.T, r Result)
	}{
		"echo": {`int main() { string s; getline(cin, s); cout << s; cerr << "log"; }`, VerdictOK, func(t *testing.T, r Result) {
			require.Equal(t, "hello", *r.Output)
			require.Equal(t, "log", *r.Stderr)
		}},
		"runtime error": {`int main() { cerr << "why"; return 3; }`, VerdictRuntimeError, func(t *testing.T, r Result) {
			require.Equal(t, 3, r.Program.ExitCode)
			require.Equal(t, "why", *r.Stderr)
		}},
		"signal":            {`int main() { abort(); }`, VerdictSignal, func(t *testing.T, r Result) { require.Equal(t, 6, r.Program.Signal) }},
		"time limit":        {`int main() { volatile int x = 0; for (;;) x = x + 1; }`, VerdictTimeLimit, nil},
		"wall time limit":   {`int main() { sleep(30); }`, VerdictWallTimeLimit, nil},
		"memory limit":      {`int main() { vector<char*> v; for (;;) { v.push_back((char*)malloc(1<<20)); memset(v.back(), 1, 1<<20); } }`, VerdictMemoryLimit, nil},
		"output limit":      {`int main() { for (;;) puts("spam"); }`, VerdictOutputLimit, func(t *testing.T, r Result) { require.Len(t, *r.Output, 64*1024) }},
		"error limit":       {`int main() { signal(SIGXFSZ, SIG_IGN); for (int i = 0; i < 100000; i++) fputs("spam", stderr); }`, VerdictOutputLimit, nil},
		"many small prints": {`int main() { for (int i = 0; i < 1000; i++) puts("ok"); }`, VerdictOK, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			view := run(t, program(t, "cpp17", include+tc.main, "hello"))
			require.Equal(t, StateFinished, view.State, view.Message)
			require.True(t, view.Compile.Success, view.Compile.Output)
			require.Equal(t, tc.verdict, view.Results[0].Program.Verdict)
			if tc.check != nil {
				tc.check(t, view.Results[0])
			}
		})
	}

	t.Run("files", func(t *testing.T) {
		t.Parallel()
		spec := program(t, "cpp17", include+"#include \"lib.h\"\nint main() { ifstream in(\"sum.in\"); int a, b; in >> a >> b; ofstream(\"sum.out\") << add(a, b); }", "1 2", "3 4")
		spec.InputName, spec.OutputName = "sum.in", "sum.out"
		require.True(t, spec.Program.AddGrader(spec.Program.Lang, "lib.cpp", []byte("int add(int a, int b) { return a + b; }")))
		spec.Program.AddHeader("lib.h", []byte("int add(int, int);"))
		view := run(t, spec)
		require.Equal(t, StateFinished, view.State, view.Message)
		require.True(t, view.Compile.Success, view.Compile.Output)
		require.Len(t, view.Results, 2)
		require.Equal(t, "3", *view.Results[0].Output)
		require.Equal(t, "7", *view.Results[1].Output)
	})

	t.Run("missing output file", func(t *testing.T) {
		t.Parallel()
		spec := program(t, "cpp17", "int main() {}", "")
		spec.OutputName = "sum.out"
		view := run(t, spec)
		require.Equal(t, VerdictOK, view.Results[0].Program.Verdict)
		require.Nil(t, view.Results[0].Output)
	})

	for lang, tc := range map[string]struct{ filename, main, extra, code string }{
		"pascal":  {"main.pas", "uses lib;\nbegin\n  writeln(answer);\nend.\n", "lib.pas", "unit lib;\ninterface\nfunction answer: string;\nimplementation\nfunction answer: string;\nbegin\n  answer := 'ok';\nend;\nend.\n"},
		"golang":  {"main.go", "package main\n\nfunc main() { println2(answer()) }\n", "answer.go", "package main\n\nimport \"fmt\"\n\nfunc answer() string { return \"ok\" }\nfunc println2(s string) { fmt.Println(s) }\n"},
		"java":    {"Solution.java", "public class Solution { public static void main(String[] a) { System.out.println(Answer.get()); } }\n", "Answer.java", "class Answer { static String get() { return \"ok\"; } }\n"},
		"haskell": {"main.hs", "import Answer\nmain = putStrLn answer\n", "Answer.hs", "module Answer where\nanswer = \"ok\"\n"},
		"kotlin":  {"main.kt", "fun main() { println(answer()) }\n", "answer.kt", "fun answer() = \"ok\"\n"},
	} {
		t.Run("two files in "+lang, func(t *testing.T) {
			t.Parallel()
			spec := program(t, lang, tc.main, "")
			spec.TimeLimit, spec.MemoryLimit = 10, 512*1024
			spec.Program.Filename, spec.Program.Standalone = tc.filename, true
			require.True(t, spec.Program.AddGrader(spec.Program.Lang, tc.extra, []byte(tc.code)))
			view := run(t, spec)
			require.True(t, view.Compile.Success, view.Compile.Output)
			require.Equal(t, "ok", strings.TrimSpace(*view.Results[0].Output), *view.Results[0].Stderr)
		})
	}

	t.Run("compile error", func(t *testing.T) {
		t.Parallel()
		view := run(t, program(t, "cpp17", "int main() { nope; }", ""))
		require.Equal(t, StateFinished, view.State)
		require.False(t, view.Compile.Success)
		require.Contains(t, view.Compile.Output, "nope")
		require.Empty(t, view.Results)
	})

	// The manager sends every process its number and adds up the answers.
	const manager = include + `int main(int argc, char** argv) {
		int n = (argc - 1) / 2, sum = 0, base; cin >> base;
		vector<FILE*> in(n), out(n);
		for (int i = 0; i < n; i++) { out[i] = fopen(argv[2*i+2], "w"); in[i] = fopen(argv[2*i+1], "r"); }
		for (int i = 0; i < n; i++) { fprintf(out[i], "%d\n", base + i); fflush(out[i]); }
		for (int i = 0; i < n; i++) { int x = 0; if (fscanf(in[i], "%d", &x) == 1) sum += x; }
		cerr << "sum " << sum; cout << 1; }`
	for name, tc := range map[string]struct {
		stdio  bool
		source string
	}{
		"communication over stdio": {true, include + "int main() { int x; cin >> x; cout << 2 * x << endl; }"},
		"communication over fifos": {false, include + "int main(int argc, char** argv) { ifstream in(argv[1]); ofstream out(argv[2]); int x; in >> x; out << 2 * x << endl; }"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := program(t, "cpp20", tc.source, "10")
			spec.Communication = &Communication{Manager: checkers.Program(langs.LanguageFromFilename("manager.cpp"), "manager.cpp", []byte(manager)), Processes: 3, UseStdin: tc.stdio}
			view := run(t, spec)
			require.Equal(t, StateFinished, view.State, view.Message)
			require.True(t, view.ManagerCompile.Success, view.ManagerCompile.Output)
			r := view.Results[0]
			require.Equal(t, "100", *r.Score)
			require.Equal(t, "sum 66", *r.Message)
			require.Equal(t, VerdictOK, r.Manager.Verdict)
			require.Len(t, r.Processes, 3)
		})
	}

	// The file size limit also applies to what runtimes keep for themselves, such as mapped files.
	programs := map[string]string{
		"c":       "#include <stdio.h>\nint main(void) { puts(\"ok\"); }\n",
		"golang":  "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"ok\") }\n",
		"haskell": "main = putStrLn \"ok\"\n",
		"java":    "public class Main { public static void main(String[] a) { System.out.println(\"ok\"); } }\n",
		"julia":   "println(\"ok\")\n",
		"kotlin":  "fun main() { println(\"ok\") }\n",
		"lean":    "def main : IO Unit := IO.println \"ok\"\n",
		"nasm":    "global main\nextern puts\nsection .data\nmsg: db \"ok\", 0\nsection .text\nmain:\n  sub rsp, 8\n  mov rdi, msg\n  call puts\n  xor eax, eax\n  add rsp, 8\n  ret\n",
		"nodejs":  "console.log('ok');\n",
		"pascal":  "begin\n  writeln('ok');\nend.\n",
		"php":     "<?php echo \"ok\\n\";\n",
		"python3": "print('ok')\n",
		"rust":    "fn main() { println!(\"ok\"); }\n",
	}
	for name, source := range programs {
		t.Run("language "+name, func(t *testing.T) {
			t.Parallel()
			spec := program(t, name, source, "")
			spec.TimeLimit, spec.MemoryLimit = 10, 512*1024
			view := run(t, spec)
			require.Equal(t, StateFinished, view.State, view.Message)
			require.True(t, view.Compile.Success, view.Compile.Output)
			require.Equal(t, VerdictOK, view.Results[0].Program.Verdict, *view.Results[0].Stderr)
			require.Equal(t, "ok", strings.TrimSpace(*view.Results[0].Output))
		})
	}

	for _, state := range []State{StateCompiling, StateRunning} {
		t.Run("cancelled while "+string(state), func(t *testing.T) {
			t.Parallel()
			spec := program(t, "cpp17", include+"int main() { for (;;) ; }", "")
			spec.TimeLimit = 20
			id := start(t, spec)
			wait(t, id, func(s State) bool { return s == state })
			require.NoError(t, service.Cancel(id, 1, false))
			view := wait(t, id, State.Final)
			require.Equal(t, StateCancelled, view.State)
			require.Empty(t, view.Results)
		})
	}

	// After the parallel tests above: everything is free again, and no program is left.
	t.Cleanup(func() {
		require.Eventually(t, func() bool {
			service.mu.Lock()
			defer service.mu.Unlock()
			return service.active == 0
		}, time.Minute, 10*time.Millisecond)
		files, err := store.Compilations().FileList()
		require.NoError(t, err)
		require.Empty(t, files)
		require.NoError(t, sched.Close(t.Context()))
	})
}
