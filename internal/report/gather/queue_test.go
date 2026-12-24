package gather_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"tentacles/internal/jobs"
	"tentacles/internal/report"
	"tentacles/internal/report/gather"
)

// alive holds the lock of a job's supervisor, as long as the test lasts.
func alive(t *testing.T, home, name string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(home, ".tentacles", "jobs", name, "alive"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
}

func TestWaitingAndPausedJobs(t *testing.T) {
	home := t.TempDir()
	for _, j := range []jobs.Job{
		{Name: "waits", State: "waiting", Why: "needs 2.0 GB of memory, 1.0 GB are free", Created: at(30), Queued: at(31)},
		{Name: "paused", State: "running", Paused: true, Why: "there was not enough memory", Created: at(20), Started: at(21), Copy: true},
		{Name: "runs", State: "running", Created: at(10), Started: at(11), Why: ""},
	} {
		j.Project, j.Command = "p", []string{"make"}
		b, err := json.Marshal(j)
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(home, ".tentacles", "jobs", j.Name, "job.json"), string(b))
	}
	alive(t, home, "paused")
	alive(t, home, "runs")

	r, err := gather.Build(gather.Source{Home: home, Status: func() (report.Status, error) { return report.Status{Mode: "working"}, nil }})
	if err != nil || len(r.Jobs) != 3 {
		t.Fatal(r.Jobs, err)
	}
	w, p, run := r.Jobs[0], r.Jobs[1], r.Jobs[2]
	if w.State != "waiting" || w.Why != "needs 2.0 GB of memory, 1.0 GB are free" || !w.Queued.Equal(at(31)) || !w.Started.IsZero() || w.OwnFolder {
		t.Errorf("%+v", w)
	}
	if p.State != "paused" || p.Why != "there was not enough memory" || !p.OwnFolder || !p.Started.Equal(at(21)) {
		t.Errorf("%+v", p)
	}
	if run.State != "running" || run.Why != "" {
		t.Errorf("%+v", run)
	}
	b, _ := json.Marshal(w)
	if strings.Contains(string(b), "started") {
		t.Error(string(b))
	}
}
