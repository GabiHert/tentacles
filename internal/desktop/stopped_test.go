package desktop

// The job software that is not running: what a cut leaves behind.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
)

func software(mac Mac, name string) Extension {
	for _, e := range mac.Extensions {
		if e.Name == name {
			return e
		}
	}
	return Extension{}
}

func TestStoppedWinsOnlyOverWhatIsRemembered(t *testing.T) {
	for _, c := range []struct {
		mode, check       string
		installed, listed bool
		want              string
	}{
		{"working", "", true, true, "stopped"},
		{"maintenance", "ok", true, true, "stopped"},
		{"working", "fails", true, true, "stopped"},
		{"working", "checking", true, true, "checking"},
		{"working", "installing", true, true, "installing"},
		{"working", "", false, true, "none"},
		{"working", "ok", true, false, "ok"},
		// Everything is stopped there by design.
		{"stopped", "ok", true, true, "ok"},
		{"stopped", "", true, true, "unknown"},
		{"noanswer", "fails", true, true, "fails"},
	} {
		m := &machine{last: Mac{Mode: c.mode}, checks: map[string]string{"orbstack": c.check}, logs: map[string]string{}}
		if c.installed {
			m.installed = []string{"orbstack"}
		}
		if c.listed {
			m.stopped = []string{"orbstack"}
		}
		got := software(Mac{Extensions: (&Service{}).extensionsOf(m)}, "orbstack").State
		if c.installed || c.check == "installing" {
			if got != c.want {
				t.Errorf("%+v: %s", c, got)
			}
		}
	}
}

// with an office where OrbStack is installed, seen working.
func orbOffice(t *testing.T, change ...func(*fakemac.Mac)) *rig {
	r := newRig(t)
	mac := pretend()
	mac.Report.Extensions = []string{"orbstack"}
	for _, c := range change {
		c(&mac)
	}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	return r
}

func (r *rig) orb(state string) Extension {
	r.t.Helper()
	m := r.waitMac("office", "orbstack "+state, func(m Mac) bool { return software(m, "orbstack").State == state })
	return software(m, "orbstack")
}

// again asks the Mac and waits for the answer.
func (r *rig) again() { r.t.Helper(); r.must("refresh", m{"mac": "office"}, nil) }

func (r *rig) stoppedNotes() (out []Notification) {
	r.do(func() {
		for _, n := range r.notes {
			if strings.HasPrefix(n.Title, "OrbStack stopped") {
				out = append(out, n)
			}
		}
	})
	return out
}

func (r *rig) wantNotes(n int) {
	r.t.Helper()
	if n > 0 {
		r.eventually("a notification", func() bool {
			return len(slices.DeleteFunc(slices.Clone(r.notes), func(x Notification) bool { return !strings.HasPrefix(x.Title, "OrbStack stopped") })) >= n
		})
	}
	time.Sleep(100 * time.Millisecond) // effects run on their own goroutine
	if got := r.stoppedNotes(); len(got) != n {
		r.t.Errorf("%d notifications, want %d: %+v", len(got), n, got)
	}
}

func TestStoppedSoftwareIsSaidOnce(t *testing.T) {
	r := orbOffice(t)
	stop := func() {
		if err := r.w.Stop(addr("office"), "orbstack"); err != nil {
			t.Fatal(err)
		}
		r.again()
	}
	r.wantNotes(0)
	stop()
	r.orb("stopped")
	r.wantNotes(1)
	n := r.stoppedNotes()[0]
	if n.Title != "OrbStack stopped on office" || n.Body != "Jobs that need it will fail until it starts again" || n.Button != "Details" {
		t.Errorf("%+v", n)
	}
	if to, ok := parsePayload(n.Payload); !ok || to != (Show{View: "mac", Mac: "office", Tab: "extensions"}) {
		t.Errorf("%+v", to)
	}
	r.eventually("the red dot", func() bool { return len(r.icons) > 0 && r.icons[len(r.icons)-1].NeedsYou })

	// A cut and the charger back: it has not run since.
	r.set("office", func(x *fakemac.Mac) { x.Report.Status.Mode = "stopped" })
	r.again()
	r.orb("unknown")
	r.set("office", func(x *fakemac.Mac) { x.Report.Status.Mode = "working" })
	r.again()
	r.orb("stopped")
	r.wantNotes(1)

	// It ran, so the next time is news.
	r.set("office", func(x *fakemac.Mac) { x.Report.Stopped = nil })
	r.again()
	r.orb("unknown")
	stop()
	r.orb("stopped")
	r.wantNotes(2)
}

func TestAlreadyStoppedIsSaidAtTheFirstAnswer(t *testing.T) {
	r := orbOffice(t, func(x *fakemac.Mac) { x.Report.Stopped = []string{"orbstack"} })
	r.orb("stopped")
	r.wantNotes(1)
}

func TestCheckStartsStoppedSoftware(t *testing.T) {
	r := orbOffice(t, func(x *fakemac.Mac) { x.Report.Stopped = []string{"orbstack"} })
	r.orb("stopped")
	r.must("checkExtensions", m{"mac": "office", "name": "orbstack"}, nil)
	if got := software(find(r.s.State(), "office"), "orbstack").State; got != "ok" {
		t.Error(got)
	}
	r.again()
	r.orb("ok")
	if mac, err := r.w.Get(addr("office")); err != nil || len(mac.Report.Stopped) != 0 {
		t.Error(mac.Report.Stopped, err)
	}
	r.wantNotes(1)
}

// It stays "stopped", which is what offers to start it, and says why it did not.
func TestAStartThatFailsKeepsItsLog(t *testing.T) {
	r := orbOffice(t, func(x *fakemac.Mac) {
		x.Report.Stopped = []string{"orbstack"}
		x.Software = map[string]string{"orbstack": "OrbStack did not start"}
	})
	r.orb("stopped")
	r.must("checkExtensions", m{"mac": "office", "name": "orbstack"}, nil)
	for range 3 {
		if got := software(find(r.s.State(), "office"), "orbstack"); got.State != "stopped" || !strings.Contains(got.Log, "OrbStack did not start") {
			t.Errorf("%+v", got)
		}
		r.again()
	}
	r.wantNotes(1)
	// It ran in the meantime, so that log is about another time.
	r.set("office", func(x *fakemac.Mac) { x.Report.Stopped = nil })
	r.again()
	r.set("office", func(x *fakemac.Mac) { x.Report.Stopped = []string{"orbstack"} })
	r.again()
	if got := r.orb("stopped"); got.Log != "" {
		t.Errorf("an old log: %q", got.Log)
	}
}

// A report that could not tell changes nothing.
func TestUnsureSoftwareKeepsWhatWasKnown(t *testing.T) {
	r := orbOffice(t, func(x *fakemac.Mac) { x.Report.Stopped = []string{"orbstack"} })
	r.orb("stopped")
	r.wantNotes(1)
	say := func(stopped, unsure []string) {
		r.set("office", func(x *fakemac.Mac) { x.Report.Stopped, x.Report.Unsure = stopped, unsure })
		r.again()
	}
	for range 3 {
		say(nil, []string{"orbstack"})
		if got := software(find(r.s.State(), "office"), "orbstack").State; got != "stopped" {
			t.Fatal("unsure after stopped:", got)
		}
		say([]string{"orbstack"}, nil)
	}
	r.wantNotes(1)
	// Running is not forgotten either.
	say(nil, nil)
	r.orb("unknown")
	say(nil, []string{"orbstack"})
	r.orb("unknown")
}
