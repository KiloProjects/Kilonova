package box

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"

	"github.com/KiloProjects/kilonova/eval"
)

// boxFilePath is where a sandbox with that root keeps boxPath. It never leaves the root: paths
// can contain names chosen by users, and the files are accessed as root.
func boxFilePath(root, boxPath string) string {
	return path.Join(root, path.Join("/", boxPath))
}

func readFile(p string, w io.Writer) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(w, f)
	return err
}

func saveFile(p string, wf eval.SaveFiler) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()

	return wf(f)
}

func writeFile(p string, r io.Reader, mode fs.FileMode) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_SYNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if err1 := f.Sync(); err1 != nil && err == nil {
		err = err1
	}
	if err1 := f.Close(); err1 != nil && err == nil {
		err = err1
	}
	return err
}

func checkFile(p string) bool {
	_, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false
		}
		slog.WarnContext(context.Background(), "File stat returned weird error", slog.String("path", p), slog.Any("err", err))
		return false
	}
	return true
}
