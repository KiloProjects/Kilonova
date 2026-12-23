package box

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/KiloProjects/kilonova/domain/config"
	"github.com/KiloProjects/kilonova/eval"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/stretchr/testify/require"
)

// TestAllowINodeKeepsOtherRestrictions: a set bit of --syscalls blocks something,
// so only the i-node bit (4) may be missing.
func TestAllowINodeKeepsOtherRestrictions(t *testing.T) {
	b := &IsolateBox{}
	require.Contains(t, b.buildRunFlags(t.Context(), &eval.RunConfig{AllowINode: true}, ""), "--syscalls=65531")
	for _, flag := range b.buildRunFlags(t.Context(), &eval.RunConfig{}, "") {
		require.NotContains(t, flag, "--syscalls")
	}
}

// TestDeviceMounts: bind mounts need root, so a symlink to /dev/null stands in
// for one. It too is a character device on another filesystem than its directory.
func TestDeviceMounts(t *testing.T) {
	dir := t.TempDir()
	mounted := filepath.Join(dir, "null")
	require.NoError(t, os.Symlink("/dev/null", mounted))
	plain := filepath.Join(dir, "zero")
	require.NoError(t, os.WriteFile(plain, nil, 0o600))

	mounts := deviceMounts([]string{mounted, plain, filepath.Join(dir, "missing")})
	require.Equal(t, []language.Directory{{In: mounted, Opts: "dev"}}, mounts)
}

// TestSandboxFileSizeLimit needs root and isolate. It runs in the grader image
// the same way as the tests in eval/tasks/compile_sandbox_test.go.
func TestSandboxFileSizeLimit(t *testing.T) {
	config.Eval.EnsureCGKeeper = os.Getenv("KN_SANDBOX_ENSURE_CG_KEEPER") == "true"
	// Clear of the box IDs of a grader on this host (low) and of the eval/tasks tests (900+).
	b, err := New(t.Context(), 950, 0, slog.Default())
	if err != nil {
		t.Skipf("isolate is not usable: %v", err)
	}
	defer b.Close()

	const limitKB = 64
	stats, err := b.RunCommand(t.Context(), []string{"/usr/bin/yes"}, &eval.RunConfig{
		OutputPath:    "/box/stdout",
		FileSizeLimit: limitKB,
		TimeLimit:     5,
		WallTimeLimit: 10,
	})
	require.NoError(t, err)
	require.Equal(t, "SG", stats.Status)
	require.Equal(t, int(syscall.SIGXFSZ), stats.ExitSignal)

	var out bytes.Buffer
	require.NoError(t, b.ReadFile("/box/stdout", &out))
	require.Equal(t, limitKB*1024, out.Len())
}
