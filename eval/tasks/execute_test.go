package tasks

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"

	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/dispatch"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/stretchr/testify/require"
)

// TestMergeStatsFirstUserFailureWins: like CMS, the first user process that
// failed decides the verdict. Being interrupted by the scheduler (SIGINT) or
// writing to a manager that already exited (SIGPIPE) is not such a failure.
func TestMergeStatsFirstUserFailureWins(t *testing.T) {
	var (
		ok          = &eval.RunStats{}
		wall        = &eval.RunStats{Status: "TO", Message: "Time limit exceeded (wall clock)"}
		crash       = &eval.RunStats{Status: "SG", ExitSignal: 11, Message: "Caught fatal signal 11"}
		nonzero     = &eval.RunStats{Status: "RE", ExitCode: 1, Message: "Exited with error status 1"}
		interrupted = &eval.RunStats{Status: "SG", ExitSignal: 2, Message: "Interrupted"}
		sigpipe     = &eval.RunStats{Status: "SG", ExitSignal: 13, Message: "Caught fatal signal 13"}
	)
	for name, tc := range map[string]struct {
		stats []*eval.RunStats
		want  string
	}{
		"all fine":                       {[]*eval.RunStats{ok, ok}, ""},
		"wall timeout":                   {[]*eval.RunStats{ok, wall}, wall.Message},
		"crash":                          {[]*eval.RunStats{crash, ok}, crash.Message},
		"first failure wins":             {[]*eval.RunStats{nonzero, wall}, nonzero.Message},
		"stopped by scheduler":           {[]*eval.RunStats{interrupted, ok}, ""},
		"manager hung up":                {[]*eval.RunStats{sigpipe, interrupted}, ""},
		"failure after run-over endings": {[]*eval.RunStats{sigpipe, interrupted, crash}, crash.Message},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, mergeStats(tc.stats...).Message)
		})
	}

	oom := &eval.RunStats{MemoryLimitExceeded: true}
	require.True(t, mergeStats(ok, oom).MemoryLimitExceeded)

	// The flag comes from the sandbox that decided the verdict, not from any of them.
	oomKilled := &eval.RunStats{Status: "SG", ExitSignal: 9, Message: "Caught fatal signal 9", MemoryLimitExceeded: true}
	oomSigpipe := &eval.RunStats{Status: "SG", ExitSignal: 13, Message: "Caught fatal signal 13", MemoryLimitExceeded: true}
	for name, tc := range map[string]struct {
		stats   []*eval.RunStats
		wantOOM bool
		wantMsg string
	}{
		"crash before oom":        {[]*eval.RunStats{crash, oomKilled}, false, crash.Message},
		"oom before crash":        {[]*eval.RunStats{oomKilled, crash}, true, oomKilled.Message},
		"clean exit oom decides":  {[]*eval.RunStats{oom, crash}, true, ""},
		"sigpipe with oom counts": {[]*eval.RunStats{oomSigpipe, crash}, true, oomSigpipe.Message},
		"oom after sigpipe":       {[]*eval.RunStats{sigpipe, oomKilled}, true, oomKilled.Message},
	} {
		t.Run(name, func(t *testing.T) {
			merged := mergeStats(tc.stats...)
			require.Equal(t, tc.wantOOM, merged.MemoryLimitExceeded)
			require.Equal(t, tc.wantMsg, merged.Message)
		})
	}
}

func TestParseResponseMemoryLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		stats eval.RunStats
		want  string
	}{
		"oom killed":              {eval.RunStats{Status: "SG", ExitSignal: 9, Message: "Caught fatal signal 9", MemoryLimitExceeded: true}, "translate:memory_limit"},
		"oom reported by parent":  {eval.RunStats{Status: "RE", ExitCode: 1, Message: "Exited with error status 1", MemoryLimitExceeded: true}, "translate:memory_limit"},
		"oom with clean exit":     {eval.RunStats{MemoryLimitExceeded: true}, "translate:memory_limit"},
		"signal 9 without oom":    {eval.RunStats{Status: "SG", ExitSignal: 9, Message: "Caught fatal signal 9"}, "Caught fatal signal 9"},
		"nonzero exit":            {eval.RunStats{Status: "RE", ExitCode: 1, Message: "Exited with error status 1"}, "Exited with error status 1"},
		"timeout wins":            {eval.RunStats{Status: "TO", Message: "Time limit exceeded", MemoryLimitExceeded: true}, "translate:timeout"},
		"sandbox error unchanged": {eval.RunStats{Status: "XX", Message: "boom", MemoryLimitExceeded: true}, "Sandbox Error: boom"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, parseResponse(t.Context(), &tc.stats, slog.New(slog.DiscardHandler), "out").Comments)
		})
	}
}

// TestCommunicationManagerOOM: a manager out of memory is not the contestant's
// memory limit, but the contestant's own failure still comes first.
func TestCommunicationManagerOOM(t *testing.T) {
	oom := &eval.RunStats{Status: "SG", ExitSignal: 9, Message: "Caught fatal signal 9", MemoryLimitExceeded: true}
	lang := language.Langs["cpp17"].GraderLang()
	for name, tc := range map[string]struct {
		user *eval.RunStats
		want string
	}{
		"user fine":    {&eval.RunStats{}, "translate:internal_error"},
		"user crashed": {&eval.RunStats{Status: "SG", ExitSignal: 11, Message: "Caught fatal signal 11"}, "Caught fatal signal 11"},
		"user oom":     {oom, "translate:memory_limit"},
	} {
		t.Run(name, func(t *testing.T) {
			task := CommunicationTask(t.Context(), 0, &CommunicationRequest{SubLang: lang, CheckerLang: lang, NumUserSandboxes: 1}, slog.New(slog.DiscardHandler))
			resp, err := task.Resolve(dispatch.Result{Box: &eval.Box2Response{Stats: oom}, UserStats: []*eval.RunStats{tc.user}}, nil)
			require.NoError(t, err)
			require.Equal(t, tc.want, resp.Comments)
			require.True(t, resp.Score.IsZero())
		})
	}
}

func TestResolveCommunication(t *testing.T) {
	lang := language.Langs["cpp17"].GraderLang()
	task := CommunicationTask(t.Context(), 64, &CommunicationRequest{SubLang: lang, CheckerLang: lang, NumUserSandboxes: 2}, slog.New(slog.DiscardHandler))
	require.Len(t, task.Request.Multibox.UserSandboxConfigs, 2)
	require.EqualValues(t, 64, task.Request.UserMemQuota)

	resp, err := task.Resolve(dispatch.Result{
		Box:       &eval.Box2Response{Stats: &eval.RunStats{Time: 3}, ByteFiles: map[string][]byte{"/box/verdict.out": []byte("0.5\n"), "/box/verdict.err": []byte("half\n")}},
		UserStats: []*eval.RunStats{{Time: 1, Memory: 10}, {Time: 2, Memory: 20}},
	}, nil)
	require.NoError(t, err)
	require.Equal(t, "50", resp.Score.String())
	require.Equal(t, BatchResponse{Time: 2, Memory: 30, Comments: "half"}, resp.BatchResponse)

	resp, err = task.Resolve(dispatch.Result{}, errors.New("grader down"))
	require.NoError(t, err)
	require.Equal(t, "translate:internal_error", resp.Comments)
}

// TestCommunicationExecutableNames: the manager and the submission can be in different languages.
func TestCommunicationExecutableNames(t *testing.T) {
	req := CommunicationTask(t.Context(), 64, &CommunicationRequest{
		SubLang: language.Langs["python3"].GraderLang(), CodeFilename: "sol.py",
		CheckerLang: language.Langs["cpp17"].GraderLang(), CheckerFilename: "manager.cpp",
		NumUserSandboxes: 1,
	}, slog.New(slog.DiscardHandler)).Request.Multibox
	for _, box := range []*eval.Box2Request{req.ManagerSandbox, req.UserSandboxConfigs[0]} {
		require.Contains(t, box.InputBucketFiles, box.Command[len(box.Command)-1])
	}
}

func TestResolveBatch(t *testing.T) {
	task := BatchTask(t.Context(), 64, &BatchRequest{
		InputName: "stdin", OutputName: "stdout", Lang: language.Langs["cpp17"].GraderLang(), OutputFile: &eval.BucketFile{Filename: "1"},
	}, slog.New(slog.DiscardHandler))
	require.EqualValues(t, 64, task.Request.MemQuota)

	for name, tc := range map[string]struct {
		box  *eval.Box2Response
		err  error
		want string
	}{
		"fine":           {&eval.Box2Response{Stats: &eval.RunStats{}, BucketFiles: []string{"/box/stdout"}}, nil, ""},
		"no output":      {&eval.Box2Response{Stats: &eval.RunStats{}}, nil, "No output file found"},
		"timeout":        {&eval.Box2Response{Stats: &eval.RunStats{Status: "TO"}}, nil, "translate:timeout"},
		"executor error": {nil, errors.New("Post http://10.0.0.1:9000/run/box3: refused"), "translate:internal_error"},
		"too large":      {nil, fmt.Errorf("%w: 9 KB", dispatch.ErrTooLarge), "translate:internal_error (task is too large: 9 KB)"},
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := task.Resolve(dispatch.Result{Box: tc.box}, tc.err)
			require.NoError(t, err)
			require.Equal(t, tc.want, resp.Comments)
		})
	}
}

// TestResolveReturnedOutput: without an OutputFile the caller gets everything the run wrote.
func TestResolveReturnedOutput(t *testing.T) {
	task := BatchTask(t.Context(), 64, &BatchRequest{
		InputName: "a.in", OutputName: "a.out", Lang: language.Langs["cpp17"].GraderLang(), Input: []byte("in"), FileSizeLimit: 8,
	}, slog.New(slog.DiscardHandler))
	box := task.Request.Box
	require.Equal(t, "in", string(box.InputByteFiles["/box/a.in"].Data))
	require.NotContains(t, box.InputBucketFiles, "/box/a.in")
	require.Empty(t, box.OutputBucketFiles)
	require.Equal(t, 8, box.RunConfig.FileSizeLimit)

	stats := &eval.RunStats{Status: "RE", ExitCode: 3, Message: "Exited with error status 3"}
	resp, err := task.Resolve(dispatch.Result{Box: &eval.Box2Response{Stats: stats, ByteFiles: map[string][]byte{"/box/a.out": []byte("out"), box.RunConfig.StderrPath: []byte("err")}}}, nil)
	require.NoError(t, err)
	require.Equal(t, &BatchResponse{Comments: stats.Message, Stats: stats, Output: []byte("out"), Stderr: []byte("err")}, resp)

	resp, err = task.Resolve(dispatch.Result{}, errors.New("grader down"))
	require.NoError(t, err)
	require.Nil(t, resp.Stats)
}

func TestResolveCommunicationProcesses(t *testing.T) {
	lang := language.Langs["cpp17"].GraderLang()
	task := CommunicationTask(t.Context(), 64, &CommunicationRequest{SubLang: lang, CheckerLang: lang, NumUserSandboxes: 2, Input: []byte("in"), FileSizeLimit: 8}, slog.New(slog.DiscardHandler))
	boxes := slices.Concat(task.Request.Multibox.UserSandboxConfigs, []*eval.Box2Request{task.Request.Multibox.ManagerSandbox})
	for _, box := range boxes {
		require.Equal(t, 8, box.RunConfig.FileSizeLimit)
	}
	require.Equal(t, "in", string(boxes[2].InputByteFiles["/box/input.txt"].Data))

	manager, users := &eval.RunStats{Time: 3}, []*eval.RunStats{{Time: 1}, {Status: "TO", Message: "wall"}}
	resp, err := task.Resolve(dispatch.Result{Box: &eval.Box2Response{Stats: manager, ByteFiles: map[string][]byte{"/box/verdict.err": []byte("why")}}, UserStats: users}, nil)
	require.NoError(t, err)
	require.Equal(t, "translate:walltimeout", resp.Comments, "the merged verdict stays")
	require.Same(t, manager, resp.Manager)
	require.Equal(t, users, resp.Users)
	require.Equal(t, "why", string(resp.ManagerStderr))
}
