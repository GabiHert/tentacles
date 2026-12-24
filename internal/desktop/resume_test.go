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
		if got, err := r.w.Get(addr("office")); err != nil || got.Report.Status.Mode != "maintenance" || r.w.Count("tentacles on") != 0 {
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
	// A Mac that cannot be asked may have it open.
	for why, change := range map[string]func(*fakemac.Mac){
		"no answer": func(x *fakemac.Mac) { x.Down = true },
		"no guard":  func(x *fakemac.Mac) { x.Report.Status = nil },
		"too old":   func(x *fakemac.Mac) { x.TooOld = true },
	} {
		status := *mac.Report.Status
		r.set("office", change)
		r.wantCode("lidopen", "resume", m{"mac": "office"})
		r.set("office", func(x *fakemac.Mac) {
			x.Down, x.TooOld, x.Report.Status = false, false, &status
		})
		stillThere(why)
	}
	// The person read the question and said yes.
	r.set("office", func(x *fakemac.Mac) { x.Report.Status.LidClosed = false })
	r.must("resume", m{"mac": "office", "confirmed": true}, nil)
	if got := find(r.s.State(), "office"); got.Mode != "stopped" {
		t.Error(got.Mode)
	}
}
