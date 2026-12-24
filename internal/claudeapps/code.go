package claudeapps

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func (a *Apps) skillPath() string {
	return filepath.Join(a.Home, ".claude", "skills", "tentacles", "SKILL.md")
}

// CodeState is missing (Claude Code never ran here), off or on.
func (a *Apps) CodeState() string {
	if _, err := os.Stat(a.skillPath()); err == nil {
		return "on"
	}
	if _, err := os.Stat(filepath.Join(a.Home, ".claude")); err != nil {
		return "missing"
	}
	return "off"
}

// ConnectCode installs the skill. A different file already there is kept.
func (a *Apps) ConnectCode(skill []byte) error {
	path := a.skillPath()
	old, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(old, skill):
		return nil
	case err == nil:
		if err := os.Rename(path, freeName(path+".bak")); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeAtomic(path, skill, 0o644)
}

// DisconnectCode removes the skill, and its folder if nothing else is in it.
func (a *Apps) DisconnectCode() error {
	if err := os.Remove(a.skillPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(filepath.Dir(a.skillPath())) // fails, rightly, when not empty
	return nil
}

// freeName is name, or name.2 and so on: an earlier copy is never overwritten.
func freeName(name string) string {
	free := name
	for i := 2; ; i++ {
		if _, err := os.Lstat(free); err != nil {
			return free
		}
		free = fmt.Sprintf("%s.%d", name, i)
	}
}
