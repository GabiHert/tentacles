package desktop

// When the app may replace itself.

import (
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
)

var release = UpdateStatus{State: "idle", Latest: "0.5.1", Newer: true}

// downloading is a rig with a release out, whose download the test ends.
func downloading(t *testing.T) (r *rig, arrive func()) {
	r = newRig(t)
	gate := make(chan struct{})
	r.update.next, r.update.download = release, gate
	return r, func() { close(gate) }
}

func (r *rig) notHanded(why string) {
	r.t.Helper()
	time.Sleep(100 * time.Millisecond)
	if r.update.handedOver() != 0 {
		r.t.Error("the app was replaced " + why)
	}
	if got := r.s.State().App.Update.State; got != "downloading" {
		r.t.Errorf("%s: shown as %s", why, got)
	}
}

func (r *rig) handed() {
	r.t.Helper()
	r.eventually("the hand over", func() bool { return r.update.handedOver() == 1 })
}

func TestAnAutomaticUpdateWaitsForTheWindow(t *testing.T) {
	r, arrive := downloading(t)
	r.start()
	r.wait("downloading", func(s State) bool { return s.App.Update.State == "downloading" })
	r.show(true) // opened while it downloads
	arrive()
	r.notHanded("under an open window")
	r.show(false)
	r.handed()
}

func TestAnAskedUpdateWaitsForActionsAndNotTheWindow(t *testing.T) {
	r, arrive := downloading(t)
	mac := pretend()
	mac.Report.Extensions = []string{"orbstack"}
	r.add("office", mac)
	r.show(true)
	r.start()
	r.mode("office", "working")
	r.wait("a release", func(s State) bool { return s.App.Update.State == "new" })
	r.must("installUpdate", m{}, nil)
	// Something done while it downloads.
	r.set("office", func(x *fakemac.Mac) { x.DelayMS = 700 })
	done := make(chan *Error)
	go func() {
		done <- r.call("installExtension", m{"mac": "office", "name": "orbstack", "password": password}, nil)
	}()
	r.waitMac("office", "installing", func(x Mac) bool { return software(x, "orbstack").State == "installing" })
	arrive()
	r.notHanded("in the middle of an install")
	if e := <-done; e != nil {
		t.Fatal(e.Message)
	}
	r.handed()
}

func TestAnUpdateWaitsForASetup(t *testing.T) {
	r, arrive := downloading(t)
	mac := pretend()
	mac.LetIn = false
	r.w.Add("new-mac.local", mac)
	r.start()
	r.wait("downloading", func(s State) bool { return s.App.Update.State == "downloading" })
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "new"}, nil)
	r.must("setupPrepare", m{"password": password}, nil) // holds the password now
	arrive()
	r.notHanded("during a setup")
	r.must("setupStop", m{}, nil)
	r.handed()
}

func TestNothingIsInstalledOnceTheAppIsBeingReplaced(t *testing.T) {
	r, arrive := downloading(t)
	arrive()
	r.add("office", pretend())
	mac := pretend()
	mac.LetIn = false
	r.w.Add("new-mac.local", mac)
	r.start()
	r.handed()
	r.mode("office", "working")
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "new"}, nil)
	r.wantCode("busy", "setupPrepare", m{"password": password})
	r.wantCode("busy", "installExtension", m{"mac": "office", "name": "orbstack", "password": password})
	r.wantCode("busy", "updateMac", m{"mac": "office", "password": password})
	// The installer did not start after all.
	r.update.mu.Lock()
	r.update.status = UpdateStatus{State: "failed", Latest: "0.5.1", Newer: true, Error: "other"}
	r.update.mu.Unlock()
	r.wait("failed", func(s State) bool { return s.App.Update.State == "failed" })
	r.must("setupPrepare", m{"password": password}, nil)
}

func TestAnUpdateGivesUpAfterADay(t *testing.T) {
	r, arrive := downloading(t)
	r.start()
	r.wait("downloading", func(s State) bool { return s.App.Update.State == "downloading" })
	r.show(true)
	arrive()
	r.notHanded("under an open window") // waiting from now
	r.advance(23 * time.Hour)
	r.notHanded("under an open window")
	r.advance(2 * time.Hour)
	r.wait("given up", func(s State) bool { return s.App.Update.State == "failed" })
	r.show(false)
	time.Sleep(100 * time.Millisecond)
	if r.update.handedOver() != 0 || r.update.started() != 1 {
		t.Error(r.update.handedOver(), r.update.started())
	}
}

// The app quits 1.5 s after the hand over: a job started now would be cut.
func TestNoJobStartsOnceTheAppIsBeingReplaced(t *testing.T) {
	r, arrive := downloading(t)
	arrive()
	r.add("office", pretend())
	r.start()
	r.handed()
	r.mode("office", "working")
	e := r.call("startJob", m{"mac": "office", "folder": t.TempDir(), "command": "npm test"}, nil)
	if e == nil || e.Code != "busy" || e.Message != "The app is about to restart with a new version." {
		t.Errorf("%+v", e)
	}
	if r.w.Count("rsync", "jobs@") != 0 {
		t.Error("the project was copied")
	}
}
