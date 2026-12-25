package desktop

import (
	"testing"

	"tentacles/internal/report"
)

// A container job looks like any other, and carries what "Run again" keeps.
func TestAContainerJobInTheApp(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Jobs = []report.Job{{Name: "p-1", Project: "p", Command: []string{"make"}, State: "succeeded",
		Image: "node:22", Keep: true, MemoryGB: 2}}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	if j := jobNamed(find(r.s.State(), "office"), "p-1"); j.Image != "node:22" || !j.Keep || j.MemoryGB != 2 {
		t.Fatalf("%+v", j)
	}
	var out struct{ Job, State string }
	r.must("startJob", m{"mac": "office", "folder": t.TempDir(), "command": "make", "image": "alpine", "keep": true, "memoryGB": 1}, &out)
	if r.w.Count("ssh", "job reserve", "--image=alpine") != 1 || r.w.Count("ssh", "job queue", "--keep") != 1 {
		t.Fatal("the image did not go")
	}
	if j := jobNamed(find(r.s.State(), "office"), out.Job); j.Image != "alpine" || !j.Keep || j.MemoryGB != 1 {
		t.Fatalf("%+v", j)
	}
}
