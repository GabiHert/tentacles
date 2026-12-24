package desktop

// A release that does not start here is restored and the old app reopened, so
// what was tried is remembered across a restart.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAReleaseIsTriedByItselfOnce(t *testing.T) {
	r := newRig(t)
	starts := 0
	run := func() {
		t.Helper()
		r.update = &fakeUpdater{next: release}
		s := r.start()
		r.wait("a release", func(s State) bool { return s.App.Update.Latest == "0.5.1" })
		time.Sleep(150 * time.Millisecond)
		starts += r.update.started()
		s.Close()
	}
	for range 3 {
		run()
	}
	if starts != 1 {
		t.Errorf("installed %d times by itself", starts)
	}
	b, err := os.ReadFile(filepath.Join(r.home, ".config", "tentacles", "app.json"))
	if err != nil || !strings.Contains(string(b), `"tried": "0.5.1"`) {
		t.Error(string(b), err)
	}
	// A person may try it again.
	r.update = &fakeUpdater{next: release}
	r.start()
	r.wait("a release", func(s State) bool { return s.App.Update.State == "new" })
	r.must("installUpdate", m{}, nil)
	if r.update.started() != 1 {
		t.Error(r.update.started())
	}
}

// Without the note on disk it would be tried again after every restart.
func TestAReleaseThatCannotBeNotedIsNotTried(t *testing.T) {
	r := newRig(t)
	r.update.next = release
	config := filepath.Join(r.home, ".config", "tentacles")
	r.show(true)
	r.start()
	r.wait("a release", func(s State) bool { return s.App.Update.State == "new" })
	// app.json cannot be written over a folder.
	if err := os.Remove(filepath.Join(config, "app.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(config, "app.json", "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.show(false)
	r.wait("failed", func(s State) bool { return s.App.Update.State == "failed" })
	if r.update.handedOver() != 0 {
		t.Error("installed")
	}
}

// Quitting or shutting down while it downloads or waits is not a try.
func TestAReleaseNeverHandedOverIsTriedAgain(t *testing.T) {
	r, arrive := downloading(t)
	s := r.start()
	r.wait("downloading", func(s State) bool { return s.App.Update.State == "downloading" })
	r.show(true)
	arrive()
	r.notHanded("under an open window")
	s.Close()
	b, err := os.ReadFile(filepath.Join(r.home, ".config", "tentacles", "app.json"))
	if err != nil || strings.Contains(string(b), "0.5.1") {
		t.Error("noted before it was handed over:", string(b), err)
	}
	r.show(false)
	r.update = &fakeUpdater{next: release}
	r.start()
	r.handed()
}
