package desktop

import (
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
)

// A Mac that is slow to refuse a password must never look as if it took it:
// the window closes its password dialog at that sign.
func TestASlowRefusalShowsNothingUnderWay(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Version = "0.4.0"
	r.add("office", mac)
	r.start()
	r.waitMac("office", "old", func(mac Mac) bool { return mac.VersionState == "old" })
	r.set("office", func(mac *fakemac.Mac) { mac.DelayMS = 700 })

	for name, in := range map[string]m{
		"updateMac":        {"mac": "office", "password": "wrong"},
		"installExtension": {"mac": "office", "name": "disk-limit", "password": "wrong"},
	} {
		done := make(chan *Error)
		go func() { done <- r.call(name, in, nil) }()
		for waiting := true; waiting; time.Sleep(5 * time.Millisecond) {
			select {
			case e := <-done:
				if e == nil || e.Code != "password" {
					t.Errorf("%s: %+v", name, e)
				}
				waiting = false
			default:
			}
			got := find(r.s.State(), "office")
			if got.VersionState == "updating" {
				t.Fatal(name, "shows updating")
			}
			for _, e := range got.Extensions {
				if e.State == "installing" {
					t.Fatal(name, "shows installing")
				}
			}
		}
	}
}
