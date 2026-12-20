package box

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeviceBindFlagsSkipsOrdinaryFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "null")
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := deviceBindFlagsFor([]string{plain, filepath.Join(dir, "missing")}); len(got) != 0 {
		t.Fatalf("expected no flags for a regular file and a missing path, got %v", got)
	}
}
