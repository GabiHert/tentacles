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
	// It says that it did not finish, and a person may try it again.
	r.update = &fakeUpdater{next: release}
	s := r.start()
	got := r.wait("a release", func(s State) bool { return s.App.Update.Latest == "0.5.1" }).App.Update
	if got.State != "failed" || got.Error != "other" {
		t.Errorf("after a rollback: %+v", got)
	}
	r.must("installUpdate", m{}, nil)
	if r.update.started() != 1 {
		t.Error(r.update.started())
	}
	s.Close()
	// The next release is news.
	next := release
	next.Latest = "0.5.2"
	r.update = &fakeUpdater{next: next}
	r.show(true)
	r.start()
	r.wait("the next release", func(s State) bool { return s.App.Update.State == "new" && s.App.Update.Latest == "0.5.2" })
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

// Once a release has run, going back to an older app by hand is no failed
// update.
func TestAReleaseThatRanIsForgotten(t *testing.T) {
	r := newRig(t)
	r.show(true)
	config := filepath.Join(r.home, ".config", "tentacles")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "app.json"), []byte(`{"version": "0.5.0", "tried": "0.5.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.start(func(d *Deps) { d.Version = "0.5.1" }).Close()
	r.update = &fakeUpdater{next: release}
	r.start()
	r.wait("a release", func(s State) bool { return s.App.Update.State == "new" })
}
