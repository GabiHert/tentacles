package gather_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"tentacles/internal/report"
	"tentacles/internal/report/gather"
)

func build(t *testing.T, home string) (report.Report, time.Duration) {
	t.Helper()
	start := time.Now()
	r, err := gather.Build(gather.Source{Home: home,
		Status: func() (report.Status, error) { return report.Status{}, errors.New("no daemon") }})
	if err != nil {
		t.Fatal(err)
	}
	return r, time.Since(start)
}

func extension(t *testing.T, home, name, script string) {
	t.Helper()
	put(t, filepath.Join(home, ".tentacles", "extensions", name+".sh"), script)
}

func TestStoppedSoftware(t *testing.T) {
	home := t.TempDir()
	marker := filepath.Join(home, "ran")
	extension(t, home, "up", "running() { true; }\n")
	extension(t, home, "down", "running() { echo noise; echo noise >&2; false; }\n")
	extension(t, home, "exits", "running() { exit 3; }\n")
	extension(t, home, "at-home", "running() { [ \"$HOME\" != '"+home+"' ]; }\n")
	// Without running(), report never runs a script.
	extension(t, home, "plain", "touch '"+marker+"'\ncheck() { false; }\n")
	// Killed, itself or what it asked, so it could not tell.
	extension(t, home, "cut-off", "running() { sh -c 'kill -9 $$'; }\n")
	// These say nothing, so they are not called stopped.
	extension(t, home, "broken", "running() {\n")
	extension(t, home, "quits", "exit 1\nrunning() { false; }\n")
	extension(t, home, "dies", "running() { kill -9 $$; }\n")

	r, _ := build(t, home)
	if got := strings.Join(r.Stopped, " "); got != "at-home down exits" {
		t.Errorf("stopped: %q", got)
	}
	if got := strings.Join(r.Unsure, " "); got != "cut-off dies" {
		t.Errorf("unsure: %q", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("ran a script with no running()")
	}
}

func TestStoppedIsNeverNullAndOlderReportsParse(t *testing.T) {
	r, _ := build(t, t.TempDir())
	if b, _ := json.Marshal(r); !strings.Contains(string(b), `"stopped":[]`) || !strings.Contains(string(b), `"unsure":[]`) {
		t.Error(string(b))
	}
	var old report.Report
	if err := json.Unmarshal([]byte(`{"version":"v1","extensions":["orbstack"]}`), &old); err != nil || len(old.Stopped) != 0 {
		t.Error(old, err)
	}
}

// All of them together get 2 s, and what does not answer is killed with
// everything it started.
func TestRunningHasALimit(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".tentacles", "extensions")
	for _, name := range []string{"hangs", "hangs-too", "hangs-three"} {
		extension(t, home, name, "running() { sleep 30 & echo \"$$ $!\" >'"+home+"/"+name+".pids'; wait; false; }\n")
	}
	extension(t, home, "down", "running() { false; }\n")
	// A child that outlives running() holds nothing open.
	extension(t, home, "leaves", "running() { sleep 5 & false; }\n")
	// Neither a pipe nor a folder can hold report up.
	if err := errors.Join(syscall.Mkfifo(filepath.Join(dir, "pipe.sh"), 0o600),
		os.Mkdir(filepath.Join(dir, "folder.sh"), 0o700)); err != nil {
		t.Fatal(err)
	}

	r, took := build(t, home)
	if got := strings.Join(r.Stopped, " "); got != "down leaves" {
		t.Errorf("stopped: %q", got)
	}
	if got := strings.Join(r.Unsure, " "); got != "hangs-three hangs-too hangs" {
		t.Errorf("unsure: %q", got)
	}
	// Three of them one after another would take 6 s.
	if took < 2*time.Second || took > 4500*time.Millisecond {
		t.Errorf("took %v", took)
	}
	for _, name := range []string{"hangs", "hangs-too", "hangs-three"} {
		b, err := os.ReadFile(filepath.Join(home, name+".pids"))
		if err != nil || len(strings.Fields(string(b))) != 2 {
			t.Fatal(name, string(b), err)
		}
		for _, f := range strings.Fields(string(b)) {
			pid, _ := strconv.Atoi(f)
			for end := time.Now().Add(10 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("%s: process %d is still there", name, pid)
				}
			}
		}
	}
}

// A running() that ends leaves nothing behind either: report runs every few
// seconds, on someone else's Mac.
func TestRunningLeavesNothingBehind(t *testing.T) {
	home := t.TempDir()
	extension(t, home, "leaves", "running() { sleep 30 & echo $! >'"+home+"/pid'; true; }\n")
	build(t, home)
	b, err := os.ReadFile(filepath.Join(home, "pid"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid == 0 {
		t.Fatal(string(b), err)
	}
	for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("what running() started is still there")
		}
	}
}
