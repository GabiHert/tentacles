package jobs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCancelKillsStubbornJobAndChildren(t *testing.T) {
	h := newRig(t)
	j := h.send("p", `trap "" TERM; (while :; do sleep 0.2; date > alive; done) & wait; sleep 60`, 0.1)
	// Not before the job ignores TERM, however slow its shell is to start.
	alive := filepath.Join(h.Path(j), "alive")
	h.until("the job runs", func() bool { _, err := os.Stat(alive); return err == nil })
	done := make(chan error)
	go func() { done <- h.Cancel(j.Name, 3*time.Second) }()
	h.until("the job is cancelling", func() bool { now := h.job(j.Name); return now.Cancelling && now.Result == "running" })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := h.ended(j.Name).Result; got != "cancelled" {
		t.Fatal(got)
	}
	var list bytes.Buffer
	if err := h.Print(&list); err != nil || !strings.Contains(list.String(), "  cancelled  ") {
		t.Fatal(list.String(), err)
	}
	os.Remove(alive)
	time.Sleep(600 * time.Millisecond)
	if _, err := os.Stat(alive); err == nil {
		t.Fatal("a child survived")
	}
	if h.Cancel(j.Name, 0) == nil {
		t.Fatal("canceled a finished job")
	}
}

// Cancelled even when the supervisor died before writing it down.
func TestCancelledSurvivesTheSupervisor(t *testing.T) {
	h := newRig(t)
	if err := os.MkdirAll(h.jobDir("p-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := h.save(Job{Name: "p-1", Project: "p", State: stateRunning}); err != nil {
		t.Fatal(err)
	}
	if got := h.job("p-1").Result; got != "interrupted" {
		t.Fatal(got)
	}
	if err := os.WriteFile(h.cancelPath("p-1"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.job("p-1").Result; got != "cancelled" {
		t.Fatal(got)
	}
}

func TestTail(t *testing.T) {
	h := newRig(t)
	j := h.send("p", `seq 1 20000; printf last`, 0.1)
	h.ended(j.Name)
	for tail, want := range map[int]string{1: "last", 3: "19999\n20000\nlast"} {
		var out bytes.Buffer
		if err := h.Logs(&out, j.Name, tail, false); err != nil || out.String() != want {
			t.Errorf("tail %d: %q, %v", tail, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := h.Logs(&out, j.Name, 99999, false); err != nil || !strings.HasPrefix(out.String(), "1\n2\n") {
		t.Fatal(err)
	}
}

func TestNamesStayInside(t *testing.T) {
	h := newRig(t)
	_, reserved := h.Reserve("../x")
	_, _, _, folder := h.Folder("../x", "")
	if h.Ready("../x") == nil || h.Ready("") == nil || reserved == nil || folder == nil || h.Forget("../p") == nil ||
		h.Cancel("../p", 0) == nil || h.Logs(new(bytes.Buffer), "../../etc", 0, false) == nil {
		t.Fatal("accepted a path as a name")
	}
}
