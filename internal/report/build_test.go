package report_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tentacles/internal/jobs"
	"tentacles/internal/report"
)

var t0 = time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func job(t *testing.T, home, name, result string, started, ended int) {
	t.Helper()
	j := jobs.Job{Name: name, Project: "p", Command: []string{"sh", "-c", "make " + name}, Started: at(started), Result: result}
	if ended != 0 {
		j.Ended = at(ended)
	}
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(home, ".tentacles", "jobs", name, "job.json"), string(b))
}

func TestHowJobsEnded(t *testing.T) {
	home := t.TempDir()
	job(t, home, "ok", "succeeded", 10, 20)
	job(t, home, "bad", "failed (exit code 3)", 30, 40)
	job(t, home, "stopped", "killed", 50, 104)        // 4 s after the stop
	job(t, home, "early", "killed", 150, 196)         // recorded just before it
	job(t, home, "alone", "killed", 210, 250)         // no stop near
	job(t, home, "lost", "", 160, 0)                  // the supervisor died
	job(t, home, "after", "", 400, 0)                 // no stop since
	job(t, home, "cancel", "cancelled", 85, 99)       // at a stop, and still cancelled
	job(t, home, "nostart", "failed: no shell", 5, 6) // never ran

	stops := []report.Stop{{At: at(100), Cause: "lid"}, {At: at(200), Cause: "charger"}, {At: at(300), Cause: "lid"}}
	r, err := report.Build(report.Source{Home: home, Version: "v1", Status: func() (report.Status, error) {
		return report.Status{Mode: "stopped", Stops: stops}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	type end struct {
		state string
		code  int
		cause string
		ended time.Time
	}
	want := map[string]end{
		"ok":      {"succeeded", 0, "", at(20)},
		"bad":     {"failed", 3, "", at(40)},
		"stopped": {"interrupted", 0, "lid", at(104)},
		"early":   {"interrupted", 0, "charger", at(196)},
		"alone":   {"failed", 137, "", at(250)},
		"lost":    {"interrupted", 0, "charger", at(200)},
		"after":   {"interrupted", 0, "", time.Time{}},
		"cancel":  {"cancelled", 0, "", at(99)},
		"nostart": {"failed", 127, "", at(6)},
	}
	got := map[string]end{}
	for _, j := range r.Jobs {
		got[j.Name] = end{j.State, j.ExitCode, j.Cause, j.Ended}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if r.Jobs[0].Name != "after" || r.Version != "v1" || r.Status == nil || r.Status.Mode != "stopped" {
		t.Fatal(r)
	}
}

func TestWhatIsInstalled(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	src := report.Source{Home: home, ClaudeDirs: []string{bin},
		Status: func() (report.Status, error) { return report.Status{}, errors.New("the daemon did not answer") }}
	r, err := report.Build(src)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	for _, want := range []string{`"status":null`, `"status_error":"the daemon did not answer"`, `"jobs":[]`, `"extensions":[]`, `"claude":{"installed":false,"signed_in":false}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}

	put(t, filepath.Join(home, ".tentacles", "extensions", "orbstack.sh"), "")
	put(t, filepath.Join(home, ".tentacles", "extensions", "claude-code.sh"), "")
	put(t, filepath.Join(home, ".tentacles", "extensions", "half.new"), "")
	put(t, filepath.Join(bin, "claude"), "")
	token := filepath.Join(home, ".config", "tentacles", "claude-token")
	put(t, token, "secret-token")
	os.Chmod(token, 0) // its presence is enough: it is never read
	r, _ = report.Build(src)
	b, _ = json.Marshal(r)
	if strings.Join(r.Extensions, " ") != "claude-code orbstack" || !r.Claude.Installed || !r.Claude.SignedIn || strings.Contains(string(b), "secret") {
		t.Fatal(string(b))
	}
}

func TestCommandText(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"sh", "-c", "a && b"}, "a && b"},
		{[]string{"zsh", "-c", "x"}, "x"},
		{[]string{"npm", "test"}, "npm test"},
		{[]string{"sh", "-c", "x", "y"}, "sh -c x y"},
		{nil, ""},
	} {
		if got := (report.Job{Command: c.in}).Text(); got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}
