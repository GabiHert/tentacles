package desktop

// ~/.config/tentacles/seen.json: when each Mac last answered, by its address,
// so that a restart does not forget it.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	homedir "tentacles/internal/home"
)

const seenEvery = time.Minute // at most one write in this long

func seenPath() (string, error) {
	dir, err := homedir.Dir()
	return filepath.Join(dir, ".config", "tentacles", "seen.json"), err
}

// loadSeen runs once, before the list of Macs is read.
func (s *Service) loadSeen() {
	s.seen = map[string]time.Time{}
	path, err := seenPath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &s.seen)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.d.Log("last seen: %v", err)
	}
	if err != nil || s.seen == nil {
		s.seen = map[string]time.Time{}
	}
}

// saveSeen writes the times if they changed and the last write was long
// enough ago. Only the watching goroutine calls it.
func (s *Service) saveSeen() {
	s.mu.Lock()
	now := s.d.Now()
	if !s.unsaved || now.Sub(s.savedAt) < seenEvery {
		s.mu.Unlock()
		return
	}
	s.unsaved, s.savedAt = false, now
	b, err := json.Marshal(s.seen)
	s.mu.Unlock()

	path, perr := seenPath()
	if err = errors.Join(err, perr); err == nil {
		err = writePrivate(path, b)
	}
	if err != nil {
		s.d.Log("last seen: %v", err)
	}
}

// writePrivate writes a file of the person's whole or not at all, readable by
// them alone.
func writePrivate(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "write-*") // made 0600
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
