package desktop

// ~/.config/tentacles/app.json: what the person chose.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	homedir "tentacles/internal/home"
)

type config struct {
	AutoUpdate  bool `json:"autoUpdate"`
	OpenAtLogin bool `json:"openAtLogin"`
	Notify      bool `json:"notify"`
	// Version is the one that ran last, to tell that an update happened.
	Version string `json:"version,omitempty"`
	// LoginSet is true once the login item was made the first time.
	LoginSet bool `json:"loginSet,omitempty"`
}

func configPath() (string, error) {
	dir, err := homedir.Dir()
	return filepath.Join(dir, ".config", "tentacles", "app.json"), err
}

// save writes the settings whole or not at all. files is held.
func (c config) save() error {
	path, err := configPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "app-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when the rename worked
	_, err = f.Write(append(b, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// loginAllowed reports whether this copy of the app may have a login item.
func (s *Service) loginAllowed() bool {
	home, err := os.UserHomeDir()
	return err == nil && loginAllowed(s.d.Exe, home, os.Getenv("TENTACLES_HOME") != "" && !s.d.installed)
}

// loadSettings runs once, before anything else does.
func (s *Service) loadSettings() {
	s.cfg = config{AutoUpdate: true, Notify: true}
	path, err := configPath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &s.cfg)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.d.Log("settings: %v", err)
		s.cfg = config{AutoUpdate: true, Notify: true}
	}
	s.update.installed = older(s.cfg.Version, s.d.Version)
	s.cfg.Version = s.d.Version
	if s.loginAllowed() && !s.cfg.LoginSet {
		s.cfg.LoginSet, s.cfg.OpenAtLogin = true, true
		if err := s.d.SetLoginItem(true); err != nil {
			s.d.Log("login item: %v", err)
			s.cfg.OpenAtLogin = false
		}
	}
	if err := s.cfg.save(); err != nil {
		s.d.Log("settings: %v", err)
	}
}
