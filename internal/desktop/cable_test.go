package desktop

import (
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
)

// A cable shows up and goes away by itself, and jobs start either way.
func TestTheCableComesAndGoes(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start(func(d *Deps) { d.Offline = func() bool { return true }; d.UselessCable = d.Offline })
	by := func(want string) {
		t.Helper()
		r.advance(time.Minute) // a poll is due
		r.wait("connection "+want, func(s State) bool {
			// This Mac has nothing but the cable: with it, it is not offline.
			other := want != "cable"
			return find(s, "office").Connection == want && s.Offline == other && s.UselessCable == other
		})
	}
	start := func() {
		t.Helper()
		r.must("startJob", m{"mac": "office", "folder": t.TempDir(), "command": "true"}, nil)
	}
	by("wifi")
	r.set("office", func(m *fakemac.Mac) { m.Cable = true })
	by("cable")
	start()
	if r.w.Count("rsync", "HostName=fe80::1%%cable-") != 1 {
		t.Error("the project did not go through the cable")
	}
	r.set("office", func(m *fakemac.Mac) { m.Cable = false })
	by("wifi")
	start()
	if n := len(r.mode("office", "working").Jobs); n != 2 {
		t.Error(n, "jobs")
	}
	r.set("office", func(m *fakemac.Mac) { m.Down = true })
	by("")
}
