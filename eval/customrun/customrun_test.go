package customrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/datastore"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/checkers"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/scratch"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"
)

// fakeSandbox compiles in one second and fails on sources with "syntax error". A program copies its
// input, except that "sleep D" also takes that long and "down" is a broken executor.
type fakeSandbox struct {
	scratch eval.Scratch
	mu      sync.Mutex
	runs    int
}

func (f *fakeSandbox) read(req *eval.Box3Request, contains string) string {
	for _, file := range req.InputFiles {
		if strings.Contains(file.BoxPath, contains) {
			r, _ := f.scratch.ReadFile(file.Identifier)
			defer r.Close()
			data, _ := io.ReadAll(r)
			return string(data)
		}
	}
	return ""
}

func (f *fakeSandbox) output(files map[string]string) (*eval.Box3Response, error) {
	resp := &eval.Box3Response{Stats: &eval.RunStats{Time: 0.5, Memory: 10}, Files: map[string]string{}}
	for path, data := range files {
		id, err := f.scratch.SaveFile(strings.NewReader(data))
		if err != nil {
			return nil, err
		}
		resp.Files[path] = id
	}
	return resp, nil
}

func (f *fakeSandbox) wait(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	f.runs++
	f.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (f *fakeSandbox) RunBox3(ctx context.Context, req *eval.Box3Request, _ int64) (*eval.Box3Response, error) {
	if source := f.read(req, "main.cpp"); source != "" {
		if err := f.wait(ctx, time.Second); err != nil {
			return nil, err
		}
		if strings.Contains(source, "syntax error") {
			resp, err := f.output(map[string]string{"/box/compilation.out": "bad syntax"})
			resp.Stats.ExitCode = 1
			return resp, err
		}
		return f.output(map[string]string{"/box/compilation.out": "", "/box/output": "binary"})
	}
	input := f.read(req, "stdin")
	if input == "down" {
		return nil, errors.New("grader down")
	}
	arg, _ := strings.CutPrefix(input, "sleep ")
	d, _ := time.ParseDuration(arg)
	if err := f.wait(ctx, d); err != nil {
		return nil, err
	}
	return f.output(map[string]string{"/box/stdout": input, "/box/.stderr": "log"})
}

func (f *fakeSandbox) RunMultibox3(ctx context.Context, req *eval.Multibox3Request, _, _ int64) (*eval.Box3Response, []*eval.RunStats, error) {
	if err := f.wait(ctx, time.Second); err != nil {
		return nil, nil, err
	}
	resp, err := f.output(map[string]string{"/box/verdict.out": "1", "/box/verdict.err": "got " + f.read(req.ManagerSandbox, "input.txt")})
	users := make([]*eval.RunStats, len(req.UserSandboxConfigs))
	for i := range users {
		users[i] = &eval.RunStats{}
	}
	if len(users) > 1 {
		users[1] = &eval.RunStats{Status: "TO", Message: "Time limit exceeded (wall clock)"}
	}
	return resp, users, err
}

func (f *fakeSandbox) Close(context.Context) error { return nil }

type fixture struct {
	*Service
	*testing.T
	sandbox *fakeSandbox
	logs    *bytes.Buffer
	cap     int
}

// withService runs f in a synctest bubble, whose clock moves only while everything waits, and
// checks that no program is left behind.
func withService(t *testing.T, f func(fx *fixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		store, err := datastore.New(afero.NewMemMapFs())
		require.NoError(t, err)
		sc := scratch.New(afero.NewMemMapFs())
		fx := &fixture{T: t, sandbox: &fakeSandbox{scratch: sc}, logs: &bytes.Buffer{}, cap: 2}
		old := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(fx.logs, nil)))
		defer slog.SetDefault(old)

		discard := slog.New(slog.DiscardHandler)
		d := dispatch.New(discard, dispatch.NewExecutor(fx.sandbox, sc, dispatch.Cost{Slots: 4, MemoryKB: 4 << 20}))
		ctx, cancel := context.WithCancel(t.Context())
		fx.Service = New(ctx, d.Runner(store, nil), store, discard, func() int { return fx.cap })
		f(fx)
		cancel()
		fx.Close()
		synctest.Wait()
		files, err := store.Compilations().FileList()
		require.NoError(t, err)
		require.Empty(t, files)
		require.Zero(t, fx.active)
		require.Empty(t, fx.waiting)
		time.Sleep(retention + time.Second)
		synctest.Wait()
		require.Empty(t, fx.executions)
	})
}

var cpp = language.Langs["cpp17"].GraderLang()

func batch(user int, source string, inputs ...string) *Job {
	spec := &Spec{
		Program:   &tasks.Program{Lang: cpp, Filename: cpp.DefaultFilename(), Source: []byte(source)},
		TimeLimit: 1, MemoryLimit: 64 * 1024, FileSizeLimit: 1, InputName: "stdin", OutputName: "stdout",
	}
	for _, input := range inputs {
		spec.Inputs = append(spec.Inputs, []byte(input))
	}
	return &Job{
		Spec: spec, UserID: user, Deadline: 30 * time.Second, PerMinute: 5,
		Limits: Limits{SourceSize: 100, InputSize: 100, Inputs: 3, Standalone: &StandaloneLimits{TimeLimit: 5, MemoryLimit: 1 << 20}},
	}
}

func (fx *fixture) create(job *Job) string {
	fx.Helper()
	id, err := fx.Create(job)
	require.NoError(fx, err)
	synctest.Wait()
	return id
}

func (fx *fixture) get(id string) *Execution {
	fx.Helper()
	synctest.Wait()
	view, err := fx.Get(id, 0, true)
	require.NoError(fx, err)
	return view
}

func TestValidate(t *testing.T) {
	withService(t, func(fx *fixture) {
		python := language.Langs["python3"].GraderLang()
		communication := func(processes int) func(*Job) {
			return func(job *Job) {
				job.Spec.Communication = &Communication{Manager: checkers.Program(cpp, "manager.cpp", []byte("m")), Processes: processes}
			}
		}
		for name, tc := range map[string]struct {
			change func(*Job)
			want   string // empty if it is valid
		}{
			"fine":            {func(*Job) {}, ""},
			"three inputs":    {func(j *Job) { j.Spec.Inputs = make([][]byte, 3) }, ""},
			"no language":     {func(j *Job) { j.Spec.Program.Lang = nil }, "Language is not available"},
			"no source":       {func(j *Job) { j.Spec.Program.Source = nil }, "Empty source"},
			"large source":    {func(j *Job) { j.Spec.Program.Source = make([]byte, 101) }, "exceeds 100 bytes"},
			"no inputs":       {func(j *Job) { j.Spec.Inputs = nil }, "No input"},
			"too many inputs": {func(j *Job) { j.Spec.Inputs = make([][]byte, 4) }, "At most 3"},
			"large input":     {func(j *Job) { j.Spec.Inputs[0] = make([]byte, 101) }, "Input exceeds 100"},
			"long time":       {func(j *Job) { j.Spec.TimeLimit = 20 }, "at most 5 seconds"},
			"no time limit":   {func(j *Job) { j.Spec.TimeLimit = 0 }, "must be positive"},
			"much memory":     {func(j *Job) { j.Spec.MemoryLimit = 2 << 20 }, "at most 1048576 KB"},
			"no memory limit": {func(j *Job) { j.Spec.MemoryLimit = 0 }, "must be positive"},
			"files":           {func(j *Job) { j.Spec.InputName, j.Spec.OutputName = "sum.in", "sum.out" }, ""},
			"path":            {func(j *Job) { j.Spec.InputName = "../sum.in" }, "Invalid input"},
			"own file":        {func(j *Job) { j.Spec.OutputName = ".stderr" }, "Invalid input"},
			"the program":     {func(j *Job) { j.Spec.OutputName = "output" }, "taken by the program"},
			"swapped streams": {func(j *Job) { j.Spec.InputName, j.Spec.OutputName = "stdout", "stdin" }, "cannot be named"},
			"extra file":      {func(j *Job) { j.Spec.Program.AddGrader(cpp, "lib.cpp", nil) }, ""},
			"large extra":     {func(j *Job) { j.Spec.Program.AddHeader("lib.h", make([]byte, 101)) }, "extra file exceeds"},
			"source twice":    {func(j *Job) { j.Spec.Program.AddGrader(cpp, "main.cpp", nil) }, "name of the source"},
			"interpreted with extra": {func(j *Job) {
				j.Spec.Program.Lang = python
				j.Spec.Program.AddGrader(python, "lib.py", nil)
			}, "single file"},
			"interpreter called compiled": {func(j *Job) {
				j.Spec.Program.Lang = language.Langs["nodejs"].GraderLang()
				j.Spec.Program.AddGrader(j.Spec.Program.Lang, "lib.js", nil)
			}, "single file"},
			"header for Java": {func(j *Job) {
				j.Spec.Program.Lang = language.Langs["java"].GraderLang()
				j.Spec.Program.AddHeader("lib.h", nil)
			}, "only allowed for C"},
			"many extra files": {func(j *Job) {
				for i := range maxExtraFiles + 1 {
					j.Spec.Program.AddHeader(fmt.Sprintf("%d.h", i), nil)
				}
			}, "At most 20 extra files"},
			"one file for both":  {func(j *Job) { j.Spec.InputName, j.Spec.OutputName = "data", "data" }, "different file names"},
			"communication":      {communication(3), ""},
			"no processes":       {communication(0), "between 1 and 3"},
			"too many processes": {communication(4), "between 1 and 3"},
			"too much memory together": {func(j *Job) {
				communication(3)(j)
				j.Limits.Standalone.MemoryLimit = 2 << 20
				j.Spec.MemoryLimit = 2 << 20
			}, "task is too large"},
			"a problem's own limits": {func(j *Job) { j.Spec.TimeLimit = 20; j.Limits.Standalone = nil }, ""},
		} {
			job := batch(1, "x", "y")
			job.Exempt = true
			tc.change(job)
			_, err := fx.Create(job)
			if tc.want == "" {
				require.NoError(t, err, name)
				continue
			}
			require.ErrorContains(t, err, tc.want, name)
			require.Equal(t, 400, kilonova.ErrorCode(err), name)
		}
	})
}

func TestLifecycle(t *testing.T) {
	withService(t, func(fx *fixture) {
		id := fx.create(batch(1, "secret-source", "sleep 1s", "secret-input"))
		require.Equal(t, &Execution{State: StateCompiling, Results: []Result{}}, fx.get(id))
		time.Sleep(1500 * time.Millisecond)
		view := fx.get(id)
		require.Equal(t, StateRunning, view.State)
		require.True(t, view.Compile.Success)
		time.Sleep(time.Second)
		view = fx.get(id)
		require.Equal(t, StateFinished, view.State)
		require.Len(t, view.Results, 2)
		require.Equal(t, Process{Verdict: VerdictOK, Time: 0.5, Memory: 10}, *view.Results[0].Program)
		require.Equal(t, "sleep 1s", *view.Results[0].Output)
		require.Equal(t, "secret-input", *view.Results[1].Output)
		require.Equal(t, "log", *view.Results[1].Stderr)

		_, err := fx.Get(id, 2, false)
		require.ErrorIs(t, err, func() error { _, err := fx.Get("nothing", 2, false); return err }(), "someone else's looks like no execution")
		require.Equal(t, 404, kilonova.ErrorCode(err))
		require.Equal(t, 404, kilonova.ErrorCode(fx.Cancel(id, 2, false)))
		require.NoError(t, fx.Cancel(id, 1, false))
		require.Equal(t, view, fx.get(id), "cancelled after it finished")

		require.Equal(t, 1, strings.Count(fx.logs.String(), "Custom execution ended"))
		require.NotContains(t, fx.logs.String(), "secret")

		time.Sleep(2 * time.Minute)
		require.Equal(t, view, fx.get(id))
		time.Sleep(8 * time.Minute)
		_, err = fx.Get(id, 1, false)
		require.Equal(t, 404, kilonova.ErrorCode(err))
	})
}

func TestCompileErrorAndFailure(t *testing.T) {
	withService(t, func(fx *fixture) {
		id := fx.create(batch(1, "syntax error", "x"))
		time.Sleep(time.Second)
		require.Equal(t, &Execution{State: StateFinished, Compile: &Compilation{Output: "bad syntax"}, Results: []Result{}}, fx.get(id))

		id = fx.create(batch(1, "x", "fine", "down"))
		time.Sleep(time.Second)
		view := fx.get(id)
		require.Equal(t, StateFailed, view.State)
		require.NotEmpty(t, view.Message)
		require.NotContains(t, view.Message, "grader down")
		require.Len(t, view.Results, 1, "no verdict for the affected input")
	})
}

func TestCommunication(t *testing.T) {
	withService(t, func(fx *fixture) {
		job := batch(1, "x", "abc")
		job.Spec.Communication = &Communication{Manager: checkers.Program(cpp, "manager.cpp", []byte("m")), Processes: 3}
		id := fx.create(job)
		time.Sleep(3 * time.Second)
		view := fx.get(id)
		require.Equal(t, StateFinished, view.State, view.Message)
		require.True(t, view.ManagerCompile.Success)
		require.Equal(t, "got abc", *view.Results[0].Message)
		require.Equal(t, "0", *view.Results[0].Score)
		require.Equal(t, VerdictOK, view.Results[0].Manager.Verdict)
		require.Equal(t, []Process{{Verdict: VerdictOK}, {Verdict: VerdictWallTimeLimit}, {Verdict: VerdictOK}}, view.Results[0].Processes)
		require.Nil(t, view.Results[0].Program)

		job = batch(1, "x", "abc")
		job.Spec.Communication = &Communication{Manager: checkers.Program(cpp, "manager.cpp", []byte("syntax error")), Processes: 1}
		id = fx.create(job)
		time.Sleep(3 * time.Second)
		require.Equal(t, &Execution{
			State: StateFinished, Compile: &Compilation{Success: true},
			ManagerCompile: &Compilation{Output: "bad syntax"}, Results: []Result{},
		}, fx.get(id))

		// A problem's manager is not ours to delete, nor to report.
		require.NoError(t, fx.store.Checkers().WriteFile("7.bin", strings.NewReader("manager")))
		job = batch(1, "x", "abc")
		job.Limits.Standalone = nil
		job.Spec.Communication = &Communication{
			Manager: &tasks.Program{Lang: cpp, Filename: "manager.cpp"}, Processes: 1,
			Prepare: func(context.Context, *dispatch.Unit) (*eval.BucketFile, error) {
				return &eval.BucketFile{Bucket: datastore.BucketTypeCheckers, Filename: "7.bin"}, nil
			},
		}
		id = fx.create(job)
		time.Sleep(3 * time.Second)
		view = fx.get(id)
		require.Equal(t, StateFinished, view.State, view.Message)
		require.Nil(t, view.ManagerCompile)
		require.Equal(t, "100", *view.Results[0].Score)
		_, err := fx.store.Checkers().Modtime("7.bin")
		require.NoError(t, err)
	})
}

func TestCancelAndExpire(t *testing.T) {
	withService(t, func(fx *fixture) {
		fx.cap = 1
		running := fx.create(batch(1, "x", "sleep 1h"))
		queued := fx.create(batch(2, "x", "never"))
		next := fx.create(batch(3, "x", "z"))
		time.Sleep(5 * time.Second)
		require.Equal(t, StateRunning, fx.get(running).State)
		require.Equal(t, StateQueued, fx.get(queued).State)

		require.NoError(t, fx.Cancel(queued, 2, false))
		require.Equal(t, StateCancelled, fx.get(queued).State)
		require.NoError(t, fx.Cancel(running, 9, true), "an admin")
		view := fx.get(running)
		require.Equal(t, StateCancelled, view.State)
		require.True(t, view.Compile.Success)
		require.Empty(t, view.Results)
		time.Sleep(time.Second)
		require.Equal(t, StateFinished, fx.get(next).State, "the capacity did not return")
		require.Equal(t, 4, fx.sandbox.runs, "the queued one ran")

		// The deadline counts from creation, in the queue too, and what was produced stays.
		long := batch(1, "x", "first", "sleep 1h")
		long.Deadline = 5 * time.Minute
		running = fx.create(long)
		queued = fx.create(batch(2, "x", "never"))
		time.Sleep(30 * time.Second)
		require.Equal(t, StateExpired, fx.get(queued).State)
		time.Sleep(30 * time.Second)
		require.Equal(t, StateRunning, fx.get(running).State)
		time.Sleep(4 * time.Minute)
		view = fx.get(running)
		require.Equal(t, StateExpired, view.State)
		require.True(t, view.Compile.Success)
		require.Len(t, view.Results, 1)
		require.Equal(t, 7, fx.sandbox.runs, "the expired one ran")

		// Shutdown ends what is left.
		fx.create(batch(1, "x", "sleep 1h"))
	})
}

func TestAdmission(t *testing.T) {
	withService(t, func(fx *fixture) {
		status := func(job *Job) int {
			_, err := fx.Create(job)
			return kilonova.ErrorCode(err)
		}
		// The cap, in creation order.
		var ids []string
		for user := range 4 {
			ids = append(ids, fx.create(batch(10+user, "x", "sleep 5s")))
		}
		states := func() (states []State) {
			for _, id := range ids {
				states = append(states, fx.get(id).State)
			}
			return states
		}
		require.Equal(t, []State{StateCompiling, StateCompiling, StateQueued, StateQueued}, states())
		require.Equal(t, 429, status(batch(12, "x", "y")), "one at a time, queued included")
		require.NoError(t, fx.Cancel(ids[1], 11, false))
		require.Equal(t, []State{StateCompiling, StateCancelled, StateCompiling, StateQueued}, states())
		time.Sleep(time.Minute)

		// The rate, and the results that are kept.
		ids = nil
		for range 5 {
			ids = append(ids, fx.create(batch(1, "x", "y")))
			time.Sleep(2 * time.Second)
		}
		require.Equal(t, 429, status(batch(1, "x", "y")))
		require.Equal(t, 400, status(batch(1, "", "y")))
		require.Equal(t, 200, status(batch(2, "x", "y")), "another user")
		exempt := batch(1, "x", "sleep 5s")
		exempt.Exempt = true
		for range 3 {
			require.Equal(t, 200, status(exempt))
			exempt = &Job{Spec: exempt.Spec, Limits: exempt.Limits, UserID: 1, Exempt: true, Deadline: time.Minute}
		}
		for i, id := range ids {
			_, err := fx.Get(id, 1, false)
			require.Equal(t, i >= 2, err == nil, "result %d", i)
		}
		time.Sleep(time.Minute)
		require.Equal(t, 200, status(batch(1, "x", "y")))
	})
}

func TestVerdicts(t *testing.T) {
	stats := map[Verdict]*eval.RunStats{
		VerdictOK:            {},
		VerdictTimeLimit:     {Status: "TO", Message: "Time limit exceeded"},
		VerdictWallTimeLimit: {Status: "TO", Message: "Time limit exceeded (wall clock)"},
		VerdictMemoryLimit:   {Status: "SG", ExitSignal: 9, MemoryLimitExceeded: true},
		VerdictOutputLimit:   {Status: "SG", ExitSignal: int(syscall.SIGXFSZ)},
		VerdictRuntimeError:  {Status: "RE", ExitCode: 3},
		VerdictSignal:        {Status: "SG", ExitSignal: 11},
		VerdictSandboxError:  {Status: "XX"},
	}
	for want, s := range stats {
		p := newProcess(s, 1, false)
		require.Equal(t, want, p.Verdict)
		require.Equal(t, s.ExitCode, p.ExitCode)
		require.Equal(t, s.ExitSignal, p.Signal)
	}
	require.Equal(t, VerdictTimeLimit, newProcess(&eval.RunStats{Time: 1.1}, 1, false).Verdict)

	spec := batch(1, "x").Spec // files of 1 KB
	full := spec.batchResult(&tasks.BatchResponse{Stats: &eval.RunStats{Status: "TO"}, Output: bytes.Repeat([]byte("a"), 1024)})
	require.Equal(t, VerdictOutputLimit, full.Program.Verdict)
	require.Equal(t, "a\uFFFDb", *spec.batchResult(&tasks.BatchResponse{Stats: &eval.RunStats{}, Output: []byte("a\xffb")}).Output)

	require.Nil(t, spec.batchResult(&tasks.BatchResponse{Stats: &eval.RunStats{}}).Output, "the file is missing, not empty")
	require.NotNil(t, spec.batchResult(&tasks.BatchResponse{Stats: &eval.RunStats{}, Output: []byte{}}).Output)

	invalid := spec.communicationResult(&tasks.CommunicationResponse{
		BatchResponse: tasks.BatchResponse{Comments: tasks.InvalidScore}, Manager: &eval.RunStats{}, ManagerStderr: []byte("why\n"),
	})
	require.Equal(t, "Invalid score\nwhy", *invalid.Message)
}
