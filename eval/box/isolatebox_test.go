package box

import (
	"testing"

	"github.com/KiloProjects/kilonova/eval"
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
