package desktop

// Ending maintenance stops everything on a Mac with its lid open, so it asks
// the Mac first.

import (
	"testing"

	"tentacles/internal/desktop/fakemac"
)

func TestResumeAsksForTheLidFirst(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Status.Mode = "maintenance"
	r.add("office", mac)
	r.start()
	if !r.mode("office", "maintenance").LidClosed {
		t.Fatal("the lid starts closed")
	}
	stillThere := func(why string) {
		t.Helper()
		if got, err := r.w.Get(addr("office")); err != nil || got.Report.Status.Mode != "maintenance" {
			t.Errorf("%s: maintenance ended", why)
		}
	}
	// Opened after the last poll, which still says closed.
	r.set("office", func(x *fakemac.Mac) { x.Report.Status.LidClosed = false })
	r.wantCode("lidopen", "resume", m{"mac": "office"})
	stillThere("open lid")
	if find(r.s.State(), "office").LidClosed {
		t.Error("the open lid is not shown")
	}
	// Whatever else goes wrong may hide an open lid too.
	for why, change := range map[string]func(*fakemac.Mac){
		"no guard":     func(x *fakemac.Mac) { x.Report.Status = nil },
		"sensors fail": func(x *fakemac.Mac) { x.Report.Status.LidClosed, x.Report.Status.SensorError = true, "no reading" },
		"older":        func(x *fakemac.Mac) { x.Report.Status.LidClosed, x.TooOld = true, true },
	} {
		status := *mac.Report.Status
		r.set("office", change)
		r.wantCode("lidopen", "resume", m{"mac": "office"})
		r.set("office", func(x *fakemac.Mac) { x.TooOld, x.Report.Status = false, &status })
		stillThere(why)
	}
	// Without an answer there is nothing to ask the person about.
	r.set("office", func(x *fakemac.Mac) { x.Down = true })
	r.wantCode("connection", "resume", m{"mac": "office"})
	r.set("office", func(x *fakemac.Mac) { x.Down = false })
	stillThere("no answer")
	// It may not even be that Mac: nothing to say yes to.
	r.set("office", func(x *fakemac.Mac) { x.KeyChanged = true })
	r.wantCode("keychanged", "resume", m{"mac": "office"})
	r.set("office", func(x *fakemac.Mac) { x.KeyChanged = false })
	stillThere("changed key")
	// The person read the question and said yes.
	r.set("office", func(x *fakemac.Mac) { x.Report.Status.LidClosed = false })
	r.must("resume", m{"mac": "office", "confirmed": true}, nil)
	if got := find(r.s.State(), "office"); got.Mode != "stopped" {
		t.Error(got.Mode)
	}
}

// The lid opens while the command is on its way.
func TestTheLidOpensOnTheWay(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Status.Mode = "maintenance"
	r.add("office", mac)
	r.start()
	r.mode("office", "maintenance")
	r.set("office", func(x *fakemac.Mac) { x.DelayMS = 1500 }) // a slow network
	answer := make(chan *Error, 1)
	go func() { answer <- r.call("resume", m{"mac": "office"}, nil) }()
	r.eventually("the command leaving", func() bool { return r.w.Count("tentacles on --if-closed") == 1 })
	r.set("office", func(x *fakemac.Mac) { x.Report.Status.LidClosed = false })
	if e := <-answer; e == nil || e.Code != "lidopen" {
		t.Errorf("%+v", e)
	}
	if got, err := r.w.Get(addr("office")); err != nil || got.Report.Status.Mode != "maintenance" {
		t.Error("the owner's session was killed", err)
	}
}

// With the lid closed, one command does it.
func TestResumeAsksNothingWhenTheLidIsClosed(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Status.Mode = "maintenance"
	r.add("office", mac)
	r.start()
	r.mode("office", "maintenance")
	r.must("resume", m{"mac": "office"}, nil)
	if got := find(r.s.State(), "office").Mode; got != "working" {
		t.Error(got)
	}
	if r.w.Count("tentacles on --if-closed") != 1 {
		t.Error("sent", r.w.Count("tentacles on"))
	}
}
