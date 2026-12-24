//go:build darwin

package jobs

// What happens between two steps: the lid opening before a start, a disk that
// takes no writes, a supervisor that died.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// processState is T while a process is stopped, Z once it ended and nobody
// waited for it, R otherwise, and empty when it is gone. It asks the kernel:
// ps is not allowed everywhere tests run.
func processState(pid int) string {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid {
		return ""
	}
	return stateLetter(k.Proc.P_stat)
}

func stateLetter(stat int8) string {
	switch stat {
	case procStopped:
		return "T"
	case procZombie:
		return "Z"
	}
	return "R"
}

// zombies counts the children of a process that nobody waited for.
func zombies(t *testing.T, parent int) (n int) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range all {
		if int(k.Eproc.Ppid) == parent && k.Proc.P_stat == procZombie {
			n++
		}
	}
	return n
}

// lidOpens stands for a lid that opens while the processes are looked at.
type lidOpens struct {
	testMac
	looked *bool
}

func (m lidOpens) MayRun() bool { return !*m.looked }
func (m lidOpens) Processes() ([]Process, error) {
	*m.looked = true
	return m.testMac.Processes()
}

// pretend is a job with a real process and no supervisor: the test holds its
// lock, and nobody else looks after it.
func (h rig) pretend(name string, change func(*Job)) (Job, int) {
	h.t.Helper()
	c := exec.Command("sleep", "60")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Dir = h.dir
	if err := c.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	j := Job{Name: name, Project: "p", State: stateRunning, Folder: "projects/p", Created: time.Now(),
		Started: time.Now(), PID: c.Process.Pid, PIDStart: startOf(c.Process.Pid)}
	change(&j)
	if err := os.MkdirAll(h.jobDir(name), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := h.save(j); err != nil {
		h.t.Fatal(err)
	}
	alive, err := os.OpenFile(h.alivePath(name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() {
		os.Chmod(h.jobDir(name), 0o700)
		alive.Close()
	})
	if err := syscall.Flock(int(alive.Fd()), syscall.LOCK_EX); err != nil {
		h.t.Fatal(err)
	}
	return j, c.Process.Pid
}

func (h rig) pauseIt(pid int) {
	h.t.Helper()
	syscall.Kill(pid, syscall.SIGSTOP)
	h.until("it is stopped", func() bool { return strings.HasPrefix(processState(pid), "T") })
}

func stopped(pid int) bool {
	time.Sleep(100 * time.Millisecond)
	return strings.HasPrefix(processState(pid), "T")
}

// The guard spares the supervisor, so the supervisor asks it too: the lid may
// have opened since the dispatcher asked.
func TestTheSupervisorAsksTheGuard(t *testing.T) {
	h := newRig(t)
	h.write("no-supervisor", "")
	j := h.send("p", "echo x >> ran", 0.1)
	queued := h.job(j.Name).Queued
	time.Sleep(time.Second)
	now := h.job(j.Name)
	if _, err := os.Stat(filepath.Join(h.Path(now), "ran")); err == nil {
		t.Fatal("it ran though the guard said no")
	}
	if !now.live() || !now.Queued.Equal(queued) {
		t.Fatalf("it lost its place: %+v", now)
	}
	h.remove("no-supervisor")
	if r := h.ended(j.Name).Result; r != "succeeded" {
		t.Fatal(r)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Path(now), "ran")); string(b) != "x\n" {
		t.Fatalf("%q", b)
	}
}

func TestTheGuardIsAskedRightBeforeAResume(t *testing.T) {
	h := newRig(t)
	j, pid := h.pretend("p-1", func(j *Job) { j.Paused = true })
	h.pauseIt(pid)
	h.Machine = lidOpens{testMac{dir: h.dir}, new(bool)}
	if err := h.apply(plan{Resume: &j}, []*Job{&j}, 50e9, nil); err != nil {
		t.Fatal(err)
	}
	if !stopped(pid) {
		t.Fatal("resumed with the lid open")
	}
}

// A cancelled job must hear the signal that ends it.
func TestACancelledJobIsNotStoppedAgain(t *testing.T) {
	h := newRig(t)
	j, pid := h.pretend("p-1", func(j *Job) { j.Paused = true })
	if err := os.WriteFile(h.cancelPath(j.Name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.apply(plan{}, []*Job{&j}, 50e9, nil); err != nil {
		t.Fatal(err)
	}
	if stopped(pid) {
		t.Error("stopped again")
	}
	j.Paused = false
	h.apply(plan{Pause: &j}, []*Job{&j}, 50e9, nil)
	if stopped(pid) {
		t.Error("paused")
	}
}

// A full disk takes no writes, and is exactly when a job has to be paused.
func TestPauseAndCancelActWithADiskThatTakesNoWrites(t *testing.T) {
	h := newRig(t)
	j, pid := h.pretend("p-1", func(*Job) {})
	if err := os.Chmod(h.jobDir(j.Name), 0o500); err != nil {
		t.Fatal(err)
	}
	h.frozen = map[string]time.Time{}
	if err := h.apply(plan{Pause: &j}, []*Job{&j}, 1e8, nil); err == nil {
		t.Error("nothing about the write")
	}
	if !stopped(pid) {
		t.Fatal("not paused")
	}
	if _, ok := h.frozen[j.Name]; !ok {
		t.Error("the pause is forgotten")
	}
	if err := h.Cancel(j.Name, 200*time.Millisecond); err == nil {
		t.Error("nothing about the write")
	}
	if s := processState(pid); s != "" && !strings.HasPrefix(s, "Z") {
		t.Fatal("still alive: ", s)
	}
}

// A dispatcher that dies between stopping a job and saying so leaves it
// stopped: the next one lets it go on.
func TestAStoppedJobNobodyPausedGoesOn(t *testing.T) {
	h := newRig(t)
	j := h.send("p", h.hold("p"), 0.1)
	h.until("it has a process", func() bool { return h.job(j.Name).PID != 0 })
	pid := h.job(j.Name).PID
	syscall.Kill(h.dispatcher(), syscall.SIGKILL)
	h.until("the dispatcher is gone", func() bool { return h.dispatcher() == 0 })
	h.pauseIt(pid)
	h.Revive()
	h.until("it goes on", func() bool { return !strings.HasPrefix(processState(pid), "T") })
	h.release("p")
	h.ended(j.Name)
}

// order looks whether the job was already called ended when its processes
// were looked for.
type order struct {
	testMac
	ended func() bool
	early *bool
}

func (m order) Processes() ([]Process, error) {
	if m.ended() {
		*m.early = true
	}
	return m.testMac.Processes()
}

// The supervisor died before it could write the pid of its job.
func TestWhatADeadSupervisorLeftIsKilledFirst(t *testing.T) {
	h := newRig(t)
	folder := filepath.Join(h.Dir, "projects", "p")
	os.MkdirAll(folder, 0o700)
	os.MkdirAll(h.jobDir("p-1"), 0o700)
	if err := h.save(Job{Name: "p-1", Project: "p", State: stateRunning, Folder: "projects/p", Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// An orphan working in the job's folder.
	c := exec.Command(os.Args[0], "leave", h.dir, "echo $$ > pid; exec sleep 60")
	c.Dir = folder
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	pid := 0
	h.until("the orphan runs", func() bool {
		b, _ := os.ReadFile(filepath.Join(folder, "pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return pid != 0
	})
	defer syscall.Kill(pid, syscall.SIGKILL)
	early := false
	h.Machine = order{testMac{dir: h.dir}, func() bool { j, _ := h.load("p-1"); return j.State == stateEnded }, &early}
	if err := h.reconcile(); err != nil {
		t.Fatal(err)
	}
	h.until("it is gone", func() bool { s := processState(pid); return s == "" || strings.HasPrefix(s, "Z") })
	if early {
		t.Error("called ended while its processes lived")
	}
}

func TestAFileUnderAnotherNameIsRefused(t *testing.T) {
	h := newRig(t)
	os.MkdirAll(h.jobDir("p-1"), 0o700)
	for _, name := range []string{"p-2", "../x"} {
		if err := os.WriteFile(filepath.Join(h.jobDir("p-1"), "job.json"), []byte(`{"name":"`+name+`","project":"p"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if all, err := h.List(); err != nil || len(all) != 0 {
			t.Error(name, all, err)
		}
	}
}

func TestCleanRemovesWhatNoJobKnows(t *testing.T) {
	h := newRig(t)
	left := []string{h.jobDir("half"), filepath.Join(h.Dir, copies, "gone")}
	for _, dir := range left {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	base := filepath.Join(h.Dir, "projects", "old")
	os.MkdirAll(base, 0o700)
	if _, err := h.Clean(false); err != nil {
		t.Fatal(err)
	}
	for _, dir := range left {
		if _, err := os.Stat(dir); err == nil {
			t.Error("left:", dir)
		}
	}
	if _, err := os.Stat(base); err != nil {
		t.Error("a project copy went without being asked for")
	}
}

// An upload that was cancelled keeps its folder while its sender may still be
// writing, not for ever.
func TestCleanDropsACancelledUploadAfterAnHour(t *testing.T) {
	h := newRig(t)
	j := h.reserve("p", nil)
	if err := h.Cancel(j.Name, 0); err != nil {
		t.Fatal(err)
	}
	h.Clean(false)
	if _, err := os.Stat(h.jobDir(j.Name)); err != nil {
		t.Fatal("dropped while its files may still arrive")
	}
	old := time.Now().Add(-61 * time.Minute)
	if err := os.Chtimes(h.cancelPath(j.Name), old, old); err != nil {
		t.Fatal(err)
	}
	h.Clean(false)
	if _, err := os.Stat(h.jobDir(j.Name)); err == nil {
		t.Fatal("still there")
	}
}

func TestAskingForTooMuchIsRefusedBeforeAPlaceIsTaken(t *testing.T) {
	h := newRig(t)
	for memory, ok := range map[int64]bool{0: true, 1e9: true, 1e6: false, 100e9: false} {
		if err := h.CheckMemory(memory); (err == nil) != ok {
			t.Error(memory, err)
		}
	}
}

// The dispatcher lives long: supervisors that ended must not pile up under it.
func TestSupervisorsAreReaped(t *testing.T) {
	h := newRig(t)
	a := h.send("a", h.hold("a"), heavy)
	b := h.send("b", "true", heavy) // the dispatcher starts it
	h.release("a")
	h.ended(a.Name)
	h.ended(b.Name)
	c := h.send("c", h.hold("c"), 0.1)
	d := h.send("d", "true", heavy)
	h.ended(d.Name)
	dispatcher := h.dispatcher()
	if dispatcher == 0 {
		t.Fatal("no dispatcher")
	}
	h.until("no zombie", func() bool { return zombies(t, dispatcher) == 0 })
	h.release("c")
	h.ended(c.Name)
}
