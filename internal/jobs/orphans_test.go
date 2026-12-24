//go:build darwin

package jobs

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Supervisor and dispatcher both dead, and no other job: what runs on must
// still be found.
func TestReviveFindsAJobNobodyLooksAfter(t *testing.T) {
	h := newRig(t)
	j, pid := h.pretend("p-1", func(*Job) {})
	if err := os.Remove(h.alivePath(j.Name)); err != nil { // as if it died
		t.Fatal(err)
	}
	if err := h.Revive(); err != nil {
		t.Fatal(err)
	}
	h.until("it is written down", func() bool { now, _ := h.load(j.Name); return now.State == stateEnded })
	h.until("its process is gone", func() bool { s := processState(pid); return s == "" || s == "Z" })
}

func TestCleanKeepsWhatItCannotRead(t *testing.T) {
	h := newRig(t)
	running, _ := h.pretend("p-1", func(j *Job) { j.Copy, j.Folder = true, copies+"/p-1" })
	dead, _ := h.pretend("p-2", func(j *Job) { j.Copy, j.Folder = true, copies+"/p-2" })
	os.Remove(h.alivePath(dead.Name))
	base := filepath.Join(h.Dir, "projects", "p")
	kept := []string{h.jobDir(running.Name), h.Path(running), base, h.jobDir(dead.Name), h.Path(dead)}
	for _, dir := range []string{h.Path(running), h.Path(dead), base} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{running.Name, dead.Name} {
		if err := os.WriteFile(filepath.Join(h.jobDir(name), "job.json"), []byte("{half"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.Clean(true)
	// The one that runs keeps everything; the other one's file and copy stay
	// too, since nobody can say what it was.
	for _, dir := range kept {
		if _, err := os.Stat(dir); err != nil {
			t.Error("deleted: ", strings.TrimPrefix(dir, h.Dir))
		}
	}
}

// A job may stop processes of its own: only what a dispatcher finds stopped
// when it first sees a job is let go.
func TestAJobMayStopItsOwnProcesses(t *testing.T) {
	h := newRig(t)
	j := h.send("p", h.hold("p"), 0.1)
	h.until("the dispatcher saw it", func() bool { return len(h.job(j.Name).Tree) > 0 })
	pid := h.job(j.Name).PID
	h.pauseIt(pid)
	time.Sleep(time.Second)
	if !stopped(pid) {
		t.Fatal("resumed behind the job's back")
	}
	syscall.Kill(pid, syscall.SIGCONT)
	h.release("p")
	h.ended(j.Name)
}

// lockFree looks whether the store's lock is held while the guard is asked.
type lockFree struct {
	testMac
	held *bool
}

func (m lockFree) MayRun() bool {
	f, err := os.Open(filepath.Join(m.dir, "t", "lock"))
	if err == nil {
		defer f.Close()
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			*m.held = true
		}
	}
	return true
}

func TestTheSupervisorAsksWithoutHoldingTheStore(t *testing.T) {
	h := newRig(t)
	for name, state := range map[string]string{"p-1": stateStarting, "p-2": stateWaiting} {
		os.MkdirAll(h.jobDir(name), 0o700)
		os.MkdirAll(filepath.Join(h.Dir, "projects", name), 0o700)
		if err := h.save(Job{Name: name, Project: "p", State: state, Folder: "projects/" + name, Command: []string{"touch", "ran"}}); err != nil {
			t.Fatal(err)
		}
	}
	asked := false
	h.Machine = lockFree{testMac{dir: h.dir}, &asked}
	for _, name := range []string{"p-1", "p-2"} {
		if err := h.Run(name); err != nil {
			t.Fatal(err)
		}
	}
	if asked {
		t.Error("the guard was asked under the store's lock")
	}
	if _, err := os.Stat(filepath.Join(h.Dir, "projects", "p-1", "ran")); err != nil {
		t.Error("the starting one did not run")
	}
	// No longer starting: it is not this supervisor's to run.
	if _, err := os.Stat(filepath.Join(h.Dir, "projects", "p-2", "ran")); err == nil {
		t.Error("ran a job that was not starting")
	}
}
