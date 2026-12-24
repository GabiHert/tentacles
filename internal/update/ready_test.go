package update

// The new app is handed to the installer only once the caller is ready.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTheInstallerWaitsForReady(t *testing.T) {
	zip := releaseZip(t)
	srv := releaseServer(t, zip, sumOf(zip))
	defer srv.Close()
	adhoc := SigInfo{Identifier: "com.example.demo", Adhoc: true}
	before := quitDelay
	quitDelay = 0
	defer func() { quitDelay = before }()
	for _, c := range []struct {
		name string
		err  error
	}{{"ready", nil}, {"gave up", errors.New("the app stayed busy")}} {
		t.Run(c.name, func(t *testing.T) {
			s, installed := newTestService(t, srv, &fakeSigner{info: map[string]SigInfo{"installed": adhoc, "unpacked": adhoc}})
			var steps []string
			s.install = func(int, string, string, string) error { steps = append(steps, "install"); return nil }
			s.d.Quit = func() { steps = append(steps, "quit") }
			s.busy = true
			s.run(installed, func(release string) error {
				if release != "1.1.0" {
					t.Error("release", release)
				}
				// Still on its way to the screens, and nothing is replaced yet.
				if st := s.Status(); st.State != "verifying" || len(steps) != 0 {
					t.Errorf("while waiting: %s %v", st.State, steps)
				}
				if _, err := os.Stat(s.stagedApp()); err != nil {
					t.Error("asked before the app was staged:", err)
				}
				steps = append(steps, "ready")
				return c.err
			})
			st := s.Status()
			if c.err == nil {
				if len(steps) != 3 || st.State != "installing" {
					t.Error(steps, st.State, st.Message)
				}
				return
			}
			if len(steps) != 1 || st.State != "failed" || st.Error != "other" {
				t.Error(steps, st.State, st.Error)
			}
			if _, err := os.Stat(filepath.Join(s.stagedApp(), "Contents")); err == nil {
				t.Error("the staged app stayed")
			}
		})
	}
}
