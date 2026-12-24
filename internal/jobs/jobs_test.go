package jobs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as the supervisor.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "supervise" {
		if err := (Store{Dir: os.Args[2]}).Run(os.Args[3]); err != nil {
			panic(err)
		}
		return
	}
	os.Exit(m.Run())
}

func store(t *testing.T) Store {
	dir := t.TempDir()
	s := Store{Dir: dir, Supervise: []string{os.Args[0], "supervise", dir}}
	if err := s.Ready("p"); err != nil {
		t.Fatal(err)
	}
	return s
}

func start(t *testing.T, s Store, cmd string) string {
	t.Helper()
	name, err := s.Start("p", []string{"sh", "-c", cmd})
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func state(t *testing.T, s Store) string {
	t.Helper()
	all, err := s.List()
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	return all[0].Result
}

func TestJobLifecycle(t *testing.T) {
	s := store(t)
	start(t, s, `echo "it's $PWD"; sleep 1; echo end >&2; exit 3`)
	if got := state(t, s); got != "running" {
		t.Fatal(got)
	}
	if _, err := s.Start("p", []string{"true"}); err == nil || !strings.Contains(err.Error(), "already running: p-") {
		t.Fatal(err)
	}
	if s.Ready("p") == nil || s.Clean(false) == nil {
		t.Fatal("slot ignored")
	}
	var out bytes.Buffer
	if err := s.Logs(&out, "", 0, true); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "/projects/p\nend\n") {
		t.Fatalf("%q", got)
	}
	if got := state(t, s); got != "failed (exit code 3)" {
		t.Fatal(got)
	}
	if err := s.Clean(true); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(s.Dir, "projects")); len(left) != 0 {
		t.Fatal(left)
	}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never:", what)
		}
	}
}

func TestCancelKillsStubbornJobAndChildren(t *testing.T) {
	s := store(t)
	name := start(t, s, `trap "" TERM; (while :; do sleep 0.2; date > alive; done) & wait; sleep 60`)
	// Not before the job ignores TERM, however slow its shell is to start.
	until(t, "the job runs", func() bool {
		_, err := os.Stat(filepath.Join(s.projectDir("p"), "alive"))
		return err == nil
	})
	done := make(chan error)
	go func() { done <- s.Cancel(name, 3*time.Second) }()
	until(t, "the job is cancelling", func() bool {
		all, err := s.List()
		return err == nil && all[0].Cancelling && all[0].Result == "running"
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := s.Logs(new(bytes.Buffer), name, 0, true); err != nil { // waits for the end
		t.Fatal(err)
	}
	if got := state(t, s); got != "cancelled" {
		t.Fatal(got)
	}
	var list bytes.Buffer
	if err := s.Print(&list); err != nil || !strings.Contains(list.String(), "  cancelled  ") {
		t.Fatal(list.String(), err)
	}
	alive := filepath.Join(s.projectDir("p"), "alive")
	os.Remove(alive)
	time.Sleep(600 * time.Millisecond)
	if _, err := os.Stat(alive); err == nil {
		t.Fatal("a child survived")
	}
	if s.Cancel(name, 0) == nil {
		t.Fatal("canceled a finished job")
	}
}

func TestSupervisorDeathFreesTheSlot(t *testing.T) {
	s := store(t)
	if err := s.save(Job{Name: "p-1"}); err == nil {
		t.Fatal("saved without a folder")
	}
	if err := os.MkdirAll(s.jobDir("p-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.save(Job{Name: "p-1", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	if got := state(t, s); got != "interrupted" {
		t.Fatal(got)
	}
	if err := s.Ready("p"); err != nil {
		t.Fatal(err)
	}
}

func TestTail(t *testing.T) {
	s := store(t)
	name := start(t, s, `seq 1 20000; printf last`)
	if err := s.Logs(new(bytes.Buffer), name, 0, true); err != nil {
		t.Fatal(err)
	}
	for tail, want := range map[int]string{1: "last", 3: "19999\n20000\nlast"} {
		var out bytes.Buffer
		if err := s.Logs(&out, name, tail, false); err != nil || out.String() != want {
			t.Errorf("tail %d: %q, %v", tail, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := s.Logs(&out, name, 99999, false); err != nil || !strings.HasPrefix(out.String(), "1\n2\n") {
		t.Fatal(err)
	}
}

func TestNamesStayInside(t *testing.T) {
	s := store(t)
	if s.Ready("../x") == nil || s.Ready("") == nil || s.Cancel("../p", 0) == nil || s.Logs(new(bytes.Buffer), "../../etc", 0, false) == nil {
		t.Fatal("accepted a path as a name")
	}
}

// Cancelled even when the supervisor died before writing it down.
func TestCancelledSurvivesTheSupervisor(t *testing.T) {
	s := store(t)
	if err := os.MkdirAll(s.jobDir("p-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.save(Job{Name: "p-1", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.cancelPath("p-1"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := state(t, s); got != "cancelled" {
		t.Fatal(got)
	}
}

// Someone looking at the jobs takes the slot for an instant.
func TestABrieflyTakenSlotIsWaitedFor(t *testing.T) {
	s := store(t)
	hold := func(d time.Duration) {
		t.Helper()
		f, err := s.lock()
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(d, func() { f.Close() })
	}
	hold(100 * time.Millisecond)
	if err := s.Ready("p"); err != nil {
		t.Fatal(err)
	}
	hold(100 * time.Millisecond)
	name, err := s.Start("p", []string{"true"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Logs(new(bytes.Buffer), name, 0, true); err != nil {
		t.Fatal(err)
	}
	hold(2 * time.Second)
	began := time.Now()
	if err := s.Ready("p"); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatal(err)
	}
	if took := time.Since(began); took < 300*time.Millisecond || took > 1500*time.Millisecond {
		t.Fatal(took)
	}
}
