package tasks

import (
	"context"
	"log/slog"
	"testing"

	"github.com/KiloProjects/kilonova/eval"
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

type multiboxScheduler struct {
	eval.BoxScheduler
	manager, user *eval.RunStats
}

func (s *multiboxScheduler) RunMultibox2(context.Context, *eval.Multibox2Request, int64, int64) (*eval.Box2Response, []*eval.RunStats, error) {
	return &eval.Box2Response{Stats: s.manager}, []*eval.RunStats{s.user}, nil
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
			resp, err := ExecuteCommunication(t.Context(), &multiboxScheduler{manager: oom, user: tc.user}, 0,
				&CommunicationRequest{SubLang: lang, CheckerLang: lang, NumUserSandboxes: 1}, slog.New(slog.DiscardHandler))
			require.NoError(t, err)
			require.Equal(t, tc.want, resp.Comments)
			require.True(t, resp.Score.IsZero())
		})
	}
}
