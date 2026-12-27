package box

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBoxFilePathStaysInside(t *testing.T) {
	const root = "/var/lib/isolate/7"
	require.Equal(t, root+"/box/sum.in", boxFilePath(root, "/box/sum.in"))
	for _, name := range []string{"/box/../../3/box/correct.out", "../../../etc/shadow", "/../x"} {
		require.Regexp(t, "^"+root+"/[^.]", boxFilePath(root, name), name)
	}
}
