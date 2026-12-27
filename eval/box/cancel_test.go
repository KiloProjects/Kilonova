package box

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/stretchr/testify/require"
)

// TestSandboxCancel needs root and isolate, like TestSandboxFileSizeLimit.
func TestSandboxCancel(t *testing.T) {
	config.Eval.EnsureCGKeeper = os.Getenv("KN_SANDBOX_ENSURE_CG_KEEPER") == "true"
	const boxID = 951
	t.Setenv("TMPDIR", t.TempDir()) // where the meta files go

	open := func(t *testing.T) eval.Sandbox {
		b, err := New(t.Context(), boxID, 0, slog.Default())
		if err != nil {
			t.Skipf("isolate is not usable: %v", err)
		}
		return b
	}
	conf := func() *eval.RunConfig { return &eval.RunConfig{TimeLimit: 20, WallTimeLimit: 20} }
	// The marker makes the processes of this test recognisable from outside the sandbox.
	const marker = "31.4159"
	stubborn := []string{"/bin/sh", "-c", "trap '' INT TERM; for i in 1 2 3; do (trap '' INT TERM; sleep " + marker + ") & done; sleep " + marker}
	requireClean := func(t *testing.T) {
		t.Helper()
		out, _ := exec.Command("pgrep", "-f", "sleep "+marker).Output()
		require.Empty(t, string(out), "processes of the cancelled run are alive")
		metas, err := filepath.Glob(filepath.Join(os.TempDir(), "kn-meta-*"))
		require.NoError(t, err)
		require.Empty(t, metas)

		b := open(t)
		stats, err := b.RunCommand(t.Context(), []string{"/bin/true"}, conf())
		require.NoError(t, err)
		require.Empty(t, stats.Status)
		require.NoError(t, b.Close())
	}

	t.Run("mid-run", func(t *testing.T) {
		b := open(t)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, func() {
			out, _ := exec.Command("pgrep", "-f", "sleep "+marker).Output()
			if len(strings.Fields(string(out))) < 4 {
				t.Errorf("the program is not running: %q", out)
			}
			cancel()
		})
		start := time.Now()
		stats, err := b.RunCommand(ctx, stubborn, conf())
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, stats)
		require.Less(t, time.Since(start), 2*time.Second)
		require.NoError(t, b.Close())
		requireClean(t)
	})

	t.Run("already done", func(t *testing.T) {
		b := open(t)
		ctx, cancel := context.WithTimeout(t.Context(), 0)
		defer cancel()
		start := time.Now()
		stats, err := b.RunCommand(ctx, stubborn, conf())
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Nil(t, stats)
		require.Less(t, time.Since(start), 50*time.Millisecond)
		require.NoError(t, b.Close())
		requireClean(t)
	})

	t.Run("while starting", func(t *testing.T) {
		for delay := time.Duration(0); delay < 12*time.Millisecond; delay += 200 * time.Microsecond {
			b := open(t)
			ctx, cancel := context.WithTimeout(t.Context(), delay)
			start := time.Now()
			stats, err := b.RunCommand(ctx, stubborn, conf())
			cancel()
			require.ErrorIs(t, err, context.DeadlineExceeded, "after %s", delay)
			require.Nil(t, stats)
			require.Less(t, time.Since(start), 150*time.Millisecond, "retried or slept")
			require.NoError(t, b.Close())
		}
		requireClean(t)
	})

	t.Run("the other side is done", func(t *testing.T) {
		b := open(t)
		ctx, cancel := context.WithCancelCause(t.Context())
		time.AfterFunc(300*time.Millisecond, func() { cancel(eval.ErrRunOver) })
		stats, err := b.RunCommand(ctx, stubborn, conf())
		require.NoError(t, err)
		require.Equal(t, "SG", stats.Status)
		require.Positive(t, stats.Memory)
		require.NoError(t, b.Close())
		requireClean(t)
	})

	t.Run("the other side is done, but isolate hangs", func(t *testing.T) {
		b := open(t)
		ctx, cancel := context.WithCancelCause(t.Context())
		time.AfterFunc(300*time.Millisecond, func() {
			exec.Command("pkill", "-STOP", "-o", "-f", "^"+isolatePath+" --box-id=951").Run()
			cancel(eval.ErrRunOver)
		})
		start := time.Now()
		stats, err := b.RunCommand(ctx, stubborn, conf())
		require.NoError(t, err)
		require.Equal(t, "SG", stats.Status)
		require.Greater(t, time.Since(start), interruptGrace)
		_, err = b.RunCommand(t.Context(), []string{"/bin/true"}, conf())
		require.ErrorIs(t, err, errDirty)
		require.NoError(t, b.Close())
		requireClean(t)
	})

	t.Run("isolate itself is killed", func(t *testing.T) {
		b := open(t)
		time.AfterFunc(500*time.Millisecond, func() { exec.Command("pkill", "-KILL", "-f", "^"+isolatePath+" --box-id=951").Run() })
		start := time.Now()
		_, err := b.RunCommand(t.Context(), stubborn, conf())
		require.True(t, errors.Is(err, errDirty), "%v", err)
		require.Less(t, time.Since(start), 500*time.Millisecond+2*interruptGrace)
		_, err = b.RunCommand(t.Context(), []string{"/bin/true"}, conf())
		require.ErrorIs(t, err, errDirty)
		require.NoError(t, b.Close())
		requireClean(t)
	})
}
