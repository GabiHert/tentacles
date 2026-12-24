package desktop

// Corner cases a review found.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
	"tentacles/internal/report"
)

// F4: a second name for a Mac that answered lately says nothing old again.
func TestARenamedMacBringsNoOldNews(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	now := time.Now()
	for _, name := range []string{"a-3", "a-2", "a-1"} {
		mac.Report.Jobs = append(mac.Report.Jobs, report.Job{Name: name, Project: "a", Command: []string{"npm", "test"},
			State: "succeeded", Started: now.Add(-50 * time.Hour), Ended: now.Add(-49 * time.Hour)})
	}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	r.list(func(l *macs.List) error {
		h := l.Macs["office"]
		delete(l.Macs, "office")
		l.Default = ""
		return l.Add("desk", string(h))
	})
	r.mode("desk", "working")
	time.Sleep(200 * time.Millisecond)
	r.do(func() {
		if len(r.notes) != 0 {
			t.Errorf("%d notifications: %+v", len(r.notes), r.notes[0])
		}
	})
}

// F5: a setup left on its last page does not keep updates off.
func TestASetupLeftOpenDoesNotBlockUpdates(t *testing.T) {
	r, arrive := downloading(t)
	arrive()
	r.update.next = UpdateStatus{}
	mac := pretend()
	mac.LetIn = false
	r.w.Add("new-mac.local", mac)
	r.show(true)
	r.start()
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "new"}, nil)
	r.must("setupPrepare", m{"password": password}, nil)
	r.must("setupInstall", m{"extensions": []string{}}, nil)
	if got := step(r.s.State()); got != "done" {
		t.Fatal(got)
	}
	r.update.mu.Lock()
	r.update.next = release
	r.update.mu.Unlock()
	r.show(false)
	r.advance(7 * time.Hour)
	r.handed()
}

// F6: the time a password is kept runs while the Mac sleeps.
func TestAPasswordExpiresByTheClock(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.LetIn = false
	r.w.Add("new-mac.local", mac)
	s := r.start()
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "new"}, nil)
	r.must("setupPrepare", m{"password": password}, nil)
	r.advance(14 * time.Minute)
	if !s.holds() {
		t.Fatal("forgotten too soon")
	}
	r.advance(8 * time.Hour) // the lid was closed all night
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		s.mu.Lock()
		held := s.setup.password != nil
		s.mu.Unlock()
		if !held {
			break
		}
		if time.Now().After(end) {
			t.Fatal("still in memory")
		}
	}
}

// 99ee624: refused is not the same as no longer held.
func TestARefusedPasswordWhileAddingSoftware(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.LetIn = false
	r.w.Add("new-mac.local", mac)
	s := r.start()
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "new"}, nil)
	r.must("setupPrepare", m{"password": password}, nil)
	if err := r.w.Set("new-mac.local", func(x *fakemac.Mac) { x.PasswordSum = fakemac.Sum("changed there") }); err != nil {
		t.Fatal(err)
	}
	r.wantCode("password", "setupInstall", m{"extensions": []string{"claude-code"}})
	if step(s.State()) != "verify" {
		t.Error(step(s.State()))
	}
}

// F7: a check or a cleaning that hangs ends.
func TestChecksAndCleaningHaveALimit(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Extensions = []string{"orbstack"}
	r.add("office", mac)
	r.start(func(d *Deps) { d.CheckLimit, d.CleanLimit = 300*time.Millisecond, 300*time.Millisecond })
	r.mode("office", "working")
	r.set("office", func(x *fakemac.Mac) { x.DelayMS = 8000 })
	for action, in := range map[string]m{"checkExtensions": {"mac": "office"}, "cleanJobs": {"mac": "office", "projects": false}} {
		start := time.Now()
		if e := r.call(action, in, nil); e == nil || !strings.Contains(e.Message, "too long") {
			t.Errorf("%s: %+v", action, e)
		}
		if took := time.Since(start); action == "checkExtensions" && took > 6*time.Second {
			t.Errorf("%s took %v", action, took)
		}
		r.set("office", func(x *fakemac.Mac) { x.DelayMS = 0 })
		r.set("office", func(x *fakemac.Mac) { x.DelayMS = 8000 })
	}
	if got := software(find(r.s.State(), "office"), "orbstack").State; got != "unknown" {
		t.Error("left as", got)
	}
}

// F8: an old notification of a Mac that is gone opens no dialog for another.
func TestOpenOfAMacThatIsGone(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	s := r.start()
	r.mode("office", "working")
	s.Open(`{"view":"mac","mac":"studio","tab":"jobs","job":"a-1","dialog":"repair"}`)
	if got := s.State().Show; got != (Show{ID: got.ID, View: "mac"}) || got.ID == 0 {
		t.Errorf("%+v", got)
	}
}

// F9: a Mac too old to report takes no job from here.
func TestNoJobOnAnOutdatedMac(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.TooOld = true
	r.add("office", mac)
	r.start()
	r.mode("office", "outdated")
	r.wantCode("blocked", "startJob", m{"mac": "office", "folder": t.TempDir(), "command": "npm test"})
}

// F10: quitting does not wait for git.
func TestCloseDoesNotWaitForGit(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	running := filepath.Join(r.w.Dir, "git-runs")
	if err := os.WriteFile(filepath.Join(r.w.Dir, "bin", "git"), []byte("#!/bin/sh\ntouch '"+running+"'\nexec sleep 20\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := r.start()
	r.mode("office", "working")
	body := []byte(`{"mac":"office","folder":"` + t.TempDir() + `","command":"x"}`)
	go s.act("startJob", body)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(running); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("git never ran")
		}
	}
	at := time.Now()
	s.Close()
	if took := time.Since(at); took > 8*time.Second {
		t.Error("Close took", took)
	}
	if r.w.Count("rsync", "jobs@") != 0 {
		t.Error("copied without knowing what to leave out")
	}
}
