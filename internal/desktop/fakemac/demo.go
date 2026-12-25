package fakemac

// What makes a fake Mac worth clicking through: jobs that run and end by
// themselves, files to bring back and a first set of Macs. A job is not a
// process: how far it got is worked out from the time it started, so nothing
// is left behind.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tentacles/internal/macs"
	"tentacles/internal/remote"
	"tentacles/internal/report"
)

// Password is what the seeded Macs take.
const Password = "jobs"

const (
	jobTime = 25 * time.Second // how long a job runs, unless SetJobTime says
	steps   = 12               // lines a job prints while it runs
)

// SetJobTime says how long a job started from now on runs.
func (w *World) SetJobTime(d time.Duration) error {
	return os.WriteFile(filepath.Join(w.Dir, "job-time"), []byte(strconv.FormatInt(int64(d), 10)), 0o600)
}

func (w *World) jobTime() time.Duration {
	b, _ := os.ReadFile(filepath.Join(w.Dir, "job-time"))
	if n, err := strconv.ParseInt(string(b), 10, 64); err == nil && n > 0 {
		return time.Duration(n)
	}
	return jobTime
}

func fails(command []string) bool { return strings.Contains(strings.Join(command, " "), "fail") }

func (m Mac) slots() int { return cmp.Or(m.Slots, 2) }

// running counts the jobs that hold a place.
func (m Mac) running() (n int) {
	for _, j := range m.Report.Jobs {
		if j.State == "running" || j.State == "paused" {
			n++
		}
	}
	return n
}

// due reports whether a job has run its time without being told, or one that
// waits has a place now.
func due(m Mac) bool {
	for _, j := range m.Report.Jobs {
		if d := m.Live[j.Name]; d > 0 && j.State == "running" && time.Since(j.Started) >= d {
			return true
		}
		if j.State == "waiting" && m.Live[j.Name] > 0 && m.running() < m.slots() {
			return true
		}
	}
	return false
}

// settle ends the jobs that ran their time and starts those that waited, the
// longest first.
func settle(m *Mac) {
	defer func() {
		// The list is newest first.
		for i := len(m.Report.Jobs) - 1; i >= 0 && m.running() < m.slots(); i-- {
			if j := &m.Report.Jobs[i]; j.State == "waiting" && m.Live[j.Name] > 0 {
				j.State, j.Why, j.Started = "running", "", time.Now()
			}
		}
	}()
	for i := range m.Report.Jobs {
		j := &m.Report.Jobs[i]
		d := m.Live[j.Name]
		if d <= 0 || j.State != "running" || time.Since(j.Started) < d {
			continue
		}
		j.State, j.Ended = "succeeded", j.Started.Add(d)
		if fails(j.Command) {
			j.State, j.ExitCode = "failed", 1
		}
	}
}

var progress = []string{
	"installing dependencies", "building", "ok  config loads", "ok  server starts", "ok  adds a job",
	"checking types", "ok  lists the jobs", "ok  cancels a job", "ok  reads the output", "linting",
	"ok  keeps the settings", "collecting results",
}

// output is what a live job has printed by now.
func output(j report.Job, d time.Duration) string {
	out := "$ " + j.Text() + "\n"
	end := time.Now()
	if !j.Ended.IsZero() {
		end = j.Ended
	}
	for i := range min(int(end.Sub(j.Started)/(d/steps)), len(progress)) {
		out += progress[i] + "\n"
	}
	switch j.State {
	case "succeeded":
		out += "6 tests passed\n"
	case "failed":
		out += "FAIL  adds two numbers: got 5, want 4\n1 test failed, exit code 1\n"
	}
	return out
}

// results writes what a job would have produced at the place a path is
// brought back to. A file already there is left as it is.
func results(path, into string) error {
	target := filepath.Join(into, filepath.Base(path))
	files := map[string]string{target: "results of a job on a demo Mac\n"}
	if filepath.Ext(target) == "" {
		files = map[string]string{
			filepath.Join(target, "index.html"): "<!doctype html>\n<title>Built on a demo Mac</title>\n",
			filepath.Join(target, "app.js"):     "console.log('built on a demo Mac');\n",
		}
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = f.WriteString(content)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func write(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

// Seed gives the world and the home folder of an app something to show:
// office is working, studio stopped with its lid open and bedroom does not
// answer. jobs@garage-mac.local is not on the list and can be added. They take
// Password, and run the version of SetLatest, 0.5.0 if it was not set.
//
// home must be TENTACLES_HOME: without it the app would read, and the fakes
// write, the person's own files. A second call changes nothing.
func Seed(w *World, home string) error {
	if env := os.Getenv("TENTACLES_HOME"); home == "" || env == "" || filepath.Clean(env) != filepath.Clean(home) {
		return errors.New("fake Macs are only seeded into TENTACLES_HOME")
	}
	if _, err := w.Get("office-mac.local"); err == nil {
		return nil // what the last run left
	}
	latest := w.Latest()
	if latest == "" {
		latest = "0.5.0"
		if err := w.SetLatest(latest); err != nil {
			return err
		}
	}
	now := time.Now()
	mac := func() Mac {
		history := make([]float64, 60)
		for i := range history {
			history[i] = float64(20 + (i*7)%40)
		}
		return Mac{PasswordSum: Sum(Password), LetIn: true, DelayMS: 200, Report: report.Report{
			Version: latest, Jobs: []report.Job{}, Extensions: []string{}, Claude: report.Claude{Installed: true},
			Status: &report.Status{Mode: "working", LidClosed: true, OnAC: true, Version: latest, Stats: &report.Stats{
				CPUPercent: 34, Cores: 10, MemoryUsed: 9 << 30, MemoryTotal: 16 << 30, DiskUsed: 5e9, DiskLimit: 20e9,
				DiskTotal: 500e9, UptimeSeconds: 93600, CPUHistory: history, MemoryHistory: history,
			}},
		}}
	}

	office := mac()
	office.Report.Extensions = []string{"orbstack"}
	// Two run and one waits for them.
	office.Report.Jobs = []report.Job{
		{Name: "api-3", Project: "api", Command: []string{"sh", "-c", "go test -race ./..."}, State: "waiting",
			Why: "needs 4.0 GB of memory, 2.1 GB are free", Queued: now.Add(-time.Minute)},
		{Name: "my-project-4", Project: "my-project", Command: []string{"sh", "-c", "npm run build"}, State: "running",
			Image: "node:22", Started: now.Add(-3 * time.Minute)},
		{Name: "api-2", Project: "api", Command: []string{"go", "vet", "./..."}, State: "running",
			Started: now.Add(-6 * time.Minute), OwnFolder: true},
		{Name: "my-project-2", Project: "my-project", Command: []string{"sh", "-c", "npm test"}, State: "succeeded",
			Started: now.Add(-40 * time.Minute), Ended: now.Add(-26 * time.Minute)},
		{Name: "api-1", Project: "api", Command: []string{"go", "test", "./..."}, State: "failed", ExitCode: 1,
			Started: now.Add(-2 * time.Hour), Ended: now.Add(-110 * time.Minute)},
	}
	// The first ends after a minute, so whoever looks sees the queue move.
	office.Live = map[string]time.Duration{"my-project-4": 4 * time.Minute, "api-3": jobTime, "api-2": 10 * time.Minute}
	office.Output = map[string]string{
		"my-project-2": "$ npm test\nok  adds two numbers\n6 tests passed\n",
		"api-1":        "$ go test ./...\n--- FAIL: TestServer\nFAIL\n",
	}

	studio := mac()
	studio.Report.Version, studio.Report.Status.Version = "0.4.0", "0.4.0"
	studio.Report.Status.Mode, studio.Report.Status.LidClosed = "stopped", false

	bedroom := mac()
	bedroom.Down = true

	garage := mac()
	garage.LetIn, garage.NotInstalled, garage.Report.Status, garage.Report.Version = false, true, nil, ""

	list := &macs.List{Macs: map[string]remote.Host{}}
	known := ""
	for _, m := range []struct {
		alias string
		mac   Mac
	}{{"office", office}, {"studio", studio}, {"bedroom", bedroom}} {
		addr := m.alias + "-mac.local"
		if err := errors.Join(w.Add(addr, m.mac), list.Add(m.alias, "jobs@"+addr)); err != nil {
			return err
		}
		known += addr + " ssh-ed25519 " + KeyBlob(addr) + "\n"
	}
	list.Default = "office"

	// bedroom answered earlier today, even when the day has barely begun.
	seen := now.Add(-2 * time.Hour)
	if midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local); seen.Before(midnight) {
		seen = midnight
	}
	lastSeen, err := json.Marshal(map[string]time.Time{"jobs@bedroom-mac.local": seen})
	if err != nil {
		return err
	}

	config := filepath.Join(home, ".config", "tentacles")
	project := filepath.Join(home, "Code", "my-project")
	return errors.Join(
		w.Add("garage-mac.local", garage),
		write(filepath.Join(home, ".ssh", "known_hosts"), known),
		write(filepath.Join(project, "README.md"), "A project to try jobs with.\n"),
		write(filepath.Join(config, "projects.json"), fmt.Sprintf("{%q: %q}\n", "my-project", project)),
		list.Save(filepath.Join(config, "macs.json")),
		write(filepath.Join(config, "seen.json"), string(lastSeen)),
	)
}
