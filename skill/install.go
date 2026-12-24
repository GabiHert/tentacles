package skill

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Install writes body to path, a SKILL.md. A different file or a link already
// there is kept under a .bak name, and what a link points to is not touched.
func Install(path string, body []byte) error {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case fi.Mode().IsRegular() && holds(path, body):
		return nil
	default:
		if err := setAside(path); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".skill-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing left to remove after the rename
	_, err = f.Write(body)
	if err := errors.Join(err, f.Chmod(0o644), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Remove takes the skill away. Only a file that is body is deleted: any other
// is renamed to a .bak name. The folder goes only if it is a real, empty one.
// Where the folder is a link to one that holds body, only the link goes: the
// file is in a folder of the person's.
func Remove(path string, body []byte) error {
	dir := filepath.Dir(path)
	if fi, err := os.Lstat(dir); err == nil && fi.Mode()&fs.ModeSymlink != 0 && holds(path, body) {
		return os.Remove(dir)
	}
	_, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case holds(path, body):
		if err := os.Remove(path); err != nil {
			return err
		}
	default:
		if err := setAside(path); err != nil {
			return err
		}
	}
	if fi, err := os.Lstat(dir); err == nil && fi.IsDir() {
		_ = os.Remove(dir) // fails, rightly, when not empty
	}
	return nil
}

func holds(path string, body []byte) bool {
	b, err := os.ReadFile(path)
	return err == nil && bytes.Equal(b, body)
}

// setAside renames path to path.bak, or .bak.2 and so on: an earlier copy is
// never overwritten.
func setAside(path string) error {
	name := path + ".bak"
	for i := 2; ; i++ {
		_, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return os.Rename(path, name)
		}
		if err != nil {
			return err
		}
		name = fmt.Sprintf("%s.bak.%d", path, i)
	}
}
