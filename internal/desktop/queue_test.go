package desktop

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/report"
)

func jobNamed(m Mac, name string) Job {
	if i := slices.IndexFunc(m.Jobs, func(j Job) bool { return j.Name == name }); i >= 0 {
		return m.Jobs[i]
	}
	return Job{}
}

func TestSeveralJobsAndAQueue(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start()
	r.mode("office", "working")
	dir := t.TempDir()
	send := func(command string, memory float64) (out struct{ Job, State, Why string }) {
		t.Helper()
		r.must("startJob", m{"mac": "office", "folder": dir, "command": command, "memoryGB": memory}, &out)
		return out
	}
	a, b := send("make a", 0), send("make b", 2)
	c := send("make c", 0)
	if a.State != "running" || b.State != "running" || a.Why != "" || c.State != "waiting" || c.Why == "" {
		t.Fatalf("%+v %+v %+v", a, b, c)
	}
	if r.w.Count("ssh", "job queue", "--memory=2") != 1 {
		t.Error("the memory asked for was not sent")
	}
	got := jobNamed(find(r.s.State(), "office"), c.Job)
	if got.State != "waiting" || got.Why != c.Why || got.Queued == nil || !got.Started.IsZero() || got.Command != "make c" {
		t.Fatalf("%+v", got)
	}
	text, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(text), `"started":""`) || !strings.Contains(string(text), `"queued":`) {
		t.Fatal(string(text), err)
	}
	// A job bringing files back reads the folder of that job.
	r.must("pull", m{"mac": "office", "job": a.Job, "folder": dir, "path": "dist"}, nil)
	if r.w.Count("ssh", "job folder", "--job="+a.Job) != 1 {
		t.Error("the folder of the job was not asked for")
	}
	// The waiting one starts when there is room, and only its end is news.
	r.set("office", func(mac *fakemac.Mac) { mac.Live[a.Job] = time.Nanosecond })
	r.must("refresh", m{}, nil)
	now := find(r.s.State(), "office")
	if jobNamed(now, a.Job).State != "succeeded" || jobNamed(now, c.Job).State != "running" || jobNamed(now, c.Job).Why != "" {
		t.Fatalf("%+v", now.Jobs)
	}
	// Cancel names one job, waiting or not.
	d := send("make d", 0)
	if d.State != "waiting" {
		t.Fatal(d)
	}
	r.must("cancelJob", m{"mac": "office", "job": d.Job}, nil)
	now = find(r.s.State(), "office")
	if jobNamed(now, d.Job).State != "cancelled" || jobNamed(now, b.Job).State != "running" {
		t.Fatalf("%+v", now.Jobs)
	}
	r.eventually("one note", func() bool { return len(r.notes) == 1 && r.notes[0].Title == "Job succeeded on office" })
}

// A Mac of the version before runs one job at a time, as it did.
func TestOneJobAtATimeOnAnOlderMac(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.OneJob = true
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	in := m{"mac": "office", "folder": t.TempDir(), "command": "make"}
	var out struct{ Job, State string }
	r.must("startJob", in, &out)
	if out.Job == "" || out.State != "running" {
		t.Fatal(out)
	}
	r.wantCode("busy", "startJob", in)
}

func TestWaitingAndPausedInTheIconAndTheNotes(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	now := time.Now()
	mac.Report.Jobs = []report.Job{
		{Name: "w-1", Project: "w", Command: []string{"make"}, State: "waiting", Why: "the Mac is short of memory", Queued: now},
		{Name: "p-1", Project: "p", Command: []string{"make"}, State: "running", Started: now},
		{Name: "r-1", Project: "r", Command: []string{"make"}, State: "running", Started: now},
	}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	r.set("office", func(mac *fakemac.Mac) {
		mac.Report.Jobs[1].State, mac.Report.Jobs[1].Why = "paused", "the jobs' disk is almost full"
	})
	r.must("refresh", m{}, nil)
	got := find(r.s.State(), "office")
	if p := jobNamed(got, "p-1"); p.State != "paused" || p.Why == "" {
		t.Fatalf("%+v", p)
	}
	if icon := IconFor(r.s.State(), time.Now()); icon.Jobs != 2 || icon.Label != "tentacles, 2 jobs running" {
		t.Error("running and paused count, waiting does not:", icon)
	}
	time.Sleep(100 * time.Millisecond)
	r.do(func() {
		if len(r.notes) != 0 {
			t.Error("waiting and paused are not news:", r.notes)
		}
	})
	// How a paused or a waiting job ends is.
	r.set("office", func(mac *fakemac.Mac) {
		mac.Report.Jobs[0].State, mac.Report.Jobs[0].ExitCode = "failed", 127
		mac.Report.Jobs[1].State, mac.Report.Jobs[1].Why = "succeeded", ""
	})
	r.must("refresh", m{}, nil)
	r.eventually("both ends", func() bool { return len(r.notes) == 2 })
}
