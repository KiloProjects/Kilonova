package email

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/KiloProjects/kilonova"
	"github.com/stretchr/testify/require"
)

func TestFileMailer(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "mail")
	m, err := NewFileMailer(dir, "")
	require.NoError(t, err)

	require.NoError(t, m.SendEmail(t.Context(), &kilonova.MailerMessage{
		To: "../../evil/x@example.com", Subject: "Reset link", PlainContent: "plain body", HTMLContent: "<p>html body</p>",
	}))

	outside, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Len(t, outside, 1, "the address must not create anything outside the mail dir")

	files, err := filepath.Glob(filepath.Join(dir, "*.eml"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	raw, err := os.ReadFile(files[0])
	require.NoError(t, err)
	for _, want := range []string{"Subject: Reset link", "From: <kilonova@localhost>", "plain body", "html body"} {
		require.Contains(t, string(raw), want)
	}
}
