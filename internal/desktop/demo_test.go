package desktop

// The demo: what a person who only opens the app gets to click through.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
)

func seeded(t *testing.T, jobTime time.Duration) *rig {
	r := newRig(t)
	if err := fakemac.Seed(r.w, r.home); err != nil {
		t.Fatal(err)
	}
	if err := r.w.SetJobTime(jobTime); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSeed(t *testing.T) {
	r := seeded(t, time.Hour)
	s := r.start()
	office := r.mode("office", "working")
	if got := software(office, "orbstack").State; got != "unknown" {
		t.Error("orbstack of office does not run:", got)
	}
	r.mode("studio", "stopped")
	last := r.mode("bedroom", "noanswer").LastSeen
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if last == nil || last.Before(midnight) || !last.Before(now) {
		t.Errorf("bedroom was last seen %v, want earlier today", last)
	}
	states := ""
	for _, j := range office.Jobs {
		states += j.State + " "
	}
	if office.Jobs[1].Image != "node:22" || office.Jobs[2].Image != "" {
		t.Errorf("one running job of the demo is a container job: %+v", office.Jobs)
	}
	if states != "waiting running running succeeded failed " || office.Jobs[0].Why == "" || !office.Jobs[0].Started.IsZero() || office.Jobs[4].ExitCode != 1 {
		t.Errorf("office: %+v", office.Jobs)
	}
	if o := office.Jobs[3]; o.Folder != "~/Code/my-project" || o.Command != "npm test" {
		t.Errorf("%+v", o)
	}
	if st := find(s.State(), "studio"); st.LidClosed || !st.OnCharger {
		t.Errorf("studio: %+v", st)
	}
	if len(s.State().Macs) != 3 {
		t.Errorf("%d Macs", len(s.State().Macs))
	}
	var out struct{ Text, Folder string }
	r.must("output", m{"mac": "office", "job": office.Jobs[4].Name}, &out)
	if !strings.Contains(out.Text, "FAIL") {
		t.Errorf("output %q", out.Text)
	}

	// Bringing files back gives a small dist folder, and replaces nothing.
	project := filepath.Join(r.home, "Code", "my-project")
	pull := m{"mac": "office", "job": office.Jobs[3].Name, "folder": "~/Code/my-project", "path": "dist"}
	r.must("pull", pull, &out)
	index := filepath.Join(project, "dist", "index.html")
	if b, err := os.ReadFile(index); err != nil || len(b) == 0 || out.Folder != "~/Code/my-project" {
		t.Errorf("%s %v %q", b, err, out.Folder)
	}
	os.WriteFile(index, []byte("mine"), 0o644)
	r.must("pull", pull, nil)
	if b, _ := os.ReadFile(index); string(b) != "mine" {
		t.Errorf("replaced with %q", b)
	}

	// The fourth Mac waits to be added.
	r.must("setupConnect", m{"address": "jobs@garage-mac.local", "alias": "garage"}, nil)
	r.must("setupPrepare", m{"password": "jobs"}, nil)
	r.must("setupInstall", m{"extensions": []string{"disk-limit", "claude-code"}}, nil)
	r.mode("garage", "maintenance")

	// A second seed keeps what the person did.
	if err := fakemac.Seed(r.w, r.home); err != nil {
		t.Fatal(err)
	}
	p, _ := macs.DefaultPath()
	if l, _ := macs.Load(p); len(l.Macs) != 4 {
		t.Errorf("%v", l.Macs)
	}
}

// Seed writes a list of Macs and SSH files: never in a home folder that the
// app does not take as its own.
func TestSeedOnlyAnIsolatedHome(t *testing.T) {
	r := newRig(t)
	other := t.TempDir()
	if err := fakemac.Seed(r.w, other); err == nil {
		t.Error("seeded a folder that is not TENTACLES_HOME")
	}
	if left, _ := os.ReadDir(other); len(left) != 0 {
		t.Errorf("%v", left)
	}
}

func TestALiveJob(t *testing.T) {
	r := seeded(t, 8*time.Second)
	r.set("office", func(mac *fakemac.Mac) { mac.Slots = 4 }) // room beside the seeded jobs
	r.show(true)
	s := r.start()
	r.mode("office", "working")
	start := func(command string) string {
		t.Helper()
		var out struct{ Job string }
		r.must("startJob", m{"mac": "office", "folder": "~/Code/my-project", "command": command}, &out)
		return out.Job
	}
	output := func(job string) string {
		var out struct{ Text string }
		r.must("output", m{"mac": "office", "job": job}, &out)
		return out.Text
	}
	// ends waits for the job to end by itself, as the polls see it.
	ends := func(job string) Job {
		t.Helper()
		var got Job
		for end := time.Now().Add(40 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			r.advance(time.Second) // the next poll is due
			for _, j := range find(s.State(), "office").Jobs {
				if j.Name == job {
					got = j
				}
			}
			if got.State != "running" {
				return got
			}
			if time.Now().After(end) {
				t.Fatalf("still running: %+v", got)
			}
		}
	}

	job := start("npm test")
	first := output(job)
	time.Sleep(3 * time.Second)
	if later := output(job); len(later) <= len(first) || !strings.HasPrefix(later, first) || !strings.Contains(later, "ok") {
		t.Errorf("output does not grow: %q then %q", first, later)
	}
	if got := ends(job); got.State != "succeeded" || got.Ended == nil || got.Ended.Sub(got.Started) != 8*time.Second {
		t.Errorf("%+v", got)
	}
	if done := output(job); !strings.Contains(done, "passed") {
		t.Errorf("%q", done)
	}

	job = start("make fail")
	if got := ends(job); got.State != "failed" || got.ExitCode != 1 {
		t.Errorf("%+v", got)
	}
	if done := output(job); !strings.Contains(done, "FAIL") {
		t.Errorf("%q", done)
	}

	r.w.SetJobTime(time.Hour)
	job = start("npm test")
	r.must("cancelJob", m{"mac": "office", "job": job}, nil)
	cancelled := output(job)
	time.Sleep(time.Second)
	if got := ends(job); got.State != "cancelled" || output(job) != cancelled {
		t.Errorf("%+v", got)
	}
}

// The calls of the fakes hold the environment, so only a test that asks for
// them gets them.
func TestCallsAreRecordedOnlyWhenAsked(t *testing.T) {
	r := newRig(t)
	t.Setenv(fakemac.Record, "")
	r.add("office", pretend())
	r.start()
	r.mode("office", "working")
	if c := r.w.Calls(); c != nil {
		t.Errorf("%v", c)
	}
}
