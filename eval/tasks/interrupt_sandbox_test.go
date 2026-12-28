package tasks_test

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/stretchr/testify/require"
)

// sandboxProcesses returns the processes, zombies aside, of the box with the given ID, by isolate's default first_uid.
func sandboxProcesses(t *testing.T, boxID int) (cmdlines []string) {
	t.Helper()
	files, err := filepath.Glob("/proc/[0-9]*/status")
	require.NoError(t, err)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue // it ended
		}
		status := string(data)
		if strings.Contains(status, fmt.Sprintf("\nUid:\t%d\t", 60000+boxID)) && !strings.Contains(status, "\nState:\tZ") {
			cmdline, _ := os.ReadFile(filepath.Join(filepath.Dir(file), "cmdline"))
			cmdlines = append(cmdlines, strings.ReplaceAll(string(cmdline), "\x00", " "))
		}
	}
	return cmdlines
}

// TestSandboxInterrupt is what a language has to pass to be marked Interruptible: its programs are
// cancelled while they run, and must leave no process alive and a sandbox that can be used again.
func TestSandboxInterrupt(t *testing.T) {
	const cpp = "#include <unistd.h>\n#include <signal.h>\nint main() { signal(SIGINT, SIG_IGN); signal(SIGTERM, SIG_IGN); if (!fork()) setsid(); volatile unsigned x = 0; for (;;) x++; }\n"
	busy := map[string]string{
		"c": cpp, "cpp11": cpp, "cpp14": cpp, "cpp17": cpp, "cpp20": cpp, "cpp23": cpp,
		"pascal":  "var x: longword;\nbegin\n  x := 0;\n  while true do x := x xor 1;\nend.\n",
		"golang":  "package main\n\nfunc main() {\n\tgo func() { for { } }()\n\tfor { }\n}\n",
		"haskell": "import Data.IORef\nmain :: IO ()\nmain = newIORef (0 :: Int) >>= loop where loop r = modifyIORef' r (+ 1) >> loop r\n",
		"java":    "public class Main { static volatile int x; public static void main(String[] a) { for (int i = 0; i < 3; i++) new Thread(() -> { while (true) x++; }).start(); while (true) x++; } }\n",
		"kotlin":  "@Volatile var x = 0\nfun main() { Thread { while (true) x++ }.start(); while (true) x++ }\n",
		"lean":    "partial def spin (n : UInt64) : IO Unit := do\n  if n == 1 then IO.println \"\"\n  spin (n + 2)\ndef main : IO Unit := spin 0\n",
		"nodejs":  "for (;;) {}\n",
		"php":     "<?php while (true) {}\n",
		"python3": "import os\nos.fork()\nwhile True: pass\n",
		"julia":   "x = 0\nwhile true\n  global x = x ⊻ 1\nend\n",
		"rust":    "fn main() { std::thread::spawn(|| loop { std::hint::spin_loop() }); loop { std::hint::spin_loop() } }\n",
	}

	s := newSandboxSlots(t, 2)
	// The manager blocks on its FIFO, which the program never writes to.
	manager := s.langs.Language("cpp17")
	require.NotNil(t, manager)
	managerFile := s.compile(t, manager, "#include <fstream>\n#include <string>\nint main(int, char** v) { std::ofstream out(v[2]); std::ifstream in(v[1]); std::string x; in >> x; puts(\"1\"); }\n#include <cstdio>\n", "manager")

	processes := func() (all []string) {
		for i := range 2 * s.slots { // the scheduler rotates twice as many boxes, starting with the next ID
			all = append(all, sandboxProcesses(t, firstTestBox+1+i)...)
		}
		return all
	}

	for name, lang := range s.langs.Languages() {
		if !lang.Interruptible() {
			continue
		}
		t.Run(name, func(t *testing.T) {
			code, ok := busy[name]
			require.True(t, ok, "no test program for this language")
			binary := s.compile(t, lang, code, name)

			batch := func() (cancel func(), wait func() error) {
				h := s.unit.Submit(t.Context(), dispatch.Speculative, tasks.BatchTask(t.Context(), 0, &tasks.BatchRequest{
					InputName: "stdin", OutputName: "stdout", MemoryLimit: 512 * 1024, TimeLimit: 20,
					CodeFilename: lang.DefaultFilename(), Lang: lang, ExecFile: binary,
					InputFile:  &eval.BucketFile{Bucket: datastore.BucketTypeTests, Filename: "1.in", Mode: 0666},
					OutputFile: &eval.BucketFile{Bucket: datastore.BucketTypeSubtests, Filename: name, Mode: 0666},
				}, slog.Default()))
				return h.Cancel, func() error { _, err := h.Wait(t.Context()); return err }
			}
			communication := func() (cancel func(), wait func() error) {
				h := s.unit.Submit(t.Context(), dispatch.Speculative, tasks.CommunicationTask(t.Context(), 0, &tasks.CommunicationRequest{
					GraderFile: managerFile, SubFile: binary, InputFile: &eval.BucketFile{Bucket: datastore.BucketTypeTests, Filename: "1.in", Mode: 0666}, MemoryLimit: 512 * 1024, TimeLimit: 20,
					SubLang: lang, CheckerLang: manager, CodeFilename: lang.DefaultFilename(), CheckerFilename: "manager.cpp", NumUserSandboxes: 1,
				}, slog.Default()))
				return h.Cancel, func() error { _, err := h.Wait(t.Context()); return err }
			}
			for kind, submit := range map[string]func() (func(), func() error){"batch": batch, "communication": communication} {
				// While the runtime is starting, and once it has been running for a while.
				for _, after := range []time.Duration{0, 30 * time.Millisecond, 700 * time.Millisecond} {
					t.Run(kind+" after "+after.String(), func(t *testing.T) {
						cancel, wait := submit()
						require.Eventually(t, func() bool { return len(processes()) > 0 }, 10*time.Second, time.Millisecond, "it never started")
						time.Sleep(after)
						require.NotEmpty(t, processes(), "it ended by itself")
						cancel()
						require.ErrorIs(t, wait(), dispatch.ErrCancelled)
						require.Eventually(t, func() bool { return len(processes()) == 0 }, time.Second, time.Millisecond, "processes survived: %v", processes())
						s.requireUsable(t)
					})
				}
			}
		})
	}
}

// requireUsable runs a program in every box, as many at once as there are slots.
func (s *sandbox) requireUsable(t *testing.T) {
	t.Helper()
	lang := s.langs.Language("python3")
	require.NotNil(t, lang)
	var handles []*dispatch.Handle[*tasks.BatchResponse]
	for i := range 2 * s.slots {
		file := "ok" + strconv.Itoa(i)
		require.NoError(t, s.store.Compilations().WriteFile(file, strings.NewReader("import time\ntime.sleep(0.05)\nprint('ok')\n")))
		handles = append(handles, s.unit.Submit(t.Context(), dispatch.Needed, tasks.BatchTask(t.Context(), 0, &tasks.BatchRequest{
			InputName: "stdin", OutputName: "stdout", MemoryLimit: 256 * 1024, TimeLimit: 5,
			CodeFilename: lang.DefaultFilename(), Lang: lang,
			ExecFile:   &eval.BucketFile{Bucket: datastore.BucketTypeCompiles, Filename: file, Mode: 0777},
			InputFile:  &eval.BucketFile{Bucket: datastore.BucketTypeTests, Filename: "1.in", Mode: 0666},
			OutputFile: &eval.BucketFile{Bucket: datastore.BucketTypeSubtests, Filename: file, Mode: 0666},
		}, slog.Default())))
	}
	for _, h := range handles {
		resp, err := h.Wait(t.Context())
		require.NoError(t, err)
		require.Empty(t, resp.Comments)
	}
}
