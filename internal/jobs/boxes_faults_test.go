//go:build darwin

package jobs

// Container jobs when things go wrong: software that is silent or hangs, output
// that cannot be followed, and containers that are nobody's or somebody else's.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Software that does not answer says nothing about its containers: none is
// limited, paused or resumed on figures nobody has.
func TestNothingIsDoneToContainersWhileTheirSoftwareIsSilent(t *testing.T) {
	a, b := boxRunning("a", 700, 0), boxRunning("b", 700, time.Minute)
	b.Cap = 2000 * mib
	r := room{Memory: 6000 * mib, DiskFree: 50e9, CPUs: 8, Used: map[string]int64{}, BoxDown: "waiting for Acme to answer"}
	if p := decide([]*Job{a, b}, r, t0.Add(time.Hour)); len(p.Caps) != 0 || p.Pause != nil {
		t.Fatalf("%+v", p)
	}
	r.DiskFree = diskShort - 1
	if p := decide([]*Job{a, b}, r, t0); p.Pause != nil {
		t.Fatal("paused", p.Pause.Name)
	}
	b.Paused, r.DiskFree = true, 50e9
	if p := decide([]*Job{a, b}, r, t0.Add(time.Hour)); p.Resume != nil {
		t.Fatal("resumed", p.Resume.Name)
	}
	// Nor on one whose use is missing from an answer.
	r = boxes(map[string]boxUse{})
	if p := decide([]*Job{a}, r, t0); len(p.Caps) != 0 {
		t.Fatal(p.Caps)
	}
}

func TestFailedStatsCutNoLimit(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:1500", h.hold("a"), 2)
	h.until("it is measured", func() bool { return h.has(a.Name) && h.raw(a.Name).PeakMemory > 0 })
	before := h.raw(a.Name).Cap
	h.write("no-stats", "")
	time.Sleep(time.Second)
	if got := h.raw(a.Name).Cap; got != before {
		t.Fatalf("limit %d MiB, was %d", got/mib, before/mib)
	}
	h.remove("no-stats")
	h.release("a")
	h.succeeded(a.Name)
}

// Output that could not be followed is saved again before the container goes,
// and the container stays while that fails.
func TestOutputThatCouldNotBeFollowedIsSaved(t *testing.T) {
	h := newRig(t).containers()
	h.write("no-logs", "")
	a := h.sendBox("a", "mem:10", "echo precious", 0.1)
	h.succeeded2(a.Name)
	h.until("the dispatcher leaves", func() bool { return h.dispatcher() == 0 })
	if !h.has(a.Name) {
		t.Fatal("removed a container whose output was never saved")
	}
	h.remove("no-logs")
	h.send("k", "true", 0.1)
	h.until("it is saved and removed", func() bool { return !h.has(a.Name) && h.output(a.Name) == "precious\n" })
}

// succeeded2 is succeeded for a job whose output is not there to be shown.
func (h rig) succeeded2(name string) {
	h.t.Helper()
	h.until(name+" succeeds", func() bool { return h.raw(name).State == stateEnded })
	if got := h.raw(name).Result; got != "succeeded" {
		h.t.Fatal(got)
	}
}

func TestOutputLostInTheMiddleIsSaved(t *testing.T) {
	h := newRig(t).containers()
	b := h.sendBox("b", "mem:10", "echo 1; "+h.hold("go")+"; echo 2; "+h.hold("end")+"; echo 3", 0.1)
	h.until("first", func() bool { return strings.Contains(h.output(b.Name), "1") })
	var said bytes.Buffer
	followed := make(chan error)
	go func() { followed <- h.Logs(&said, b.Name, 0, true) }()
	h.write("no-logs", "")
	h.killCommands()
	h.release("go")
	time.Sleep(1500 * time.Millisecond)
	h.remove("no-logs")
	h.release("end")
	h.succeeded2(b.Name)
	h.until("saved", func() bool { return h.output(b.Name) == "1\n2\n3\n" })
	if err := <-followed; err != nil || !strings.HasSuffix(said.String(), "3\n") {
		t.Errorf("who followed: %q %v", said.String(), err)
	}
	h.until("the container goes", func() bool { return !h.has(b.Name) })
}

// inRun is true once a slow "docker run" has begun.
func (h rig) inRun() bool {
	_, err := os.Stat(filepath.Join(h.dir, "in-run"))
	return err == nil
}

// killCommands kills the container commands of this test, not the containers.
func (h rig) killCommands() {
	all, err := ThisMac{}.Processes()
	if err != nil {
		h.t.Fatal(err)
	}
	for _, p := range all {
		if p.PID != os.Getpid() && strings.HasSuffix(p.Path, "/docker") && strings.Contains(p.Path, filepath.Base(h.dir)) {
			syscall.Kill(p.PID, syscall.SIGKILL)
		}
	}
}

func (h rig) up(name string) bool {
	s := processState(h.box(name).Pid)
	return s != "" && s != "Z"
}

func TestAContainerThatComesLateIsKilled(t *testing.T) {
	h := newRig(t).containers()
	h.write("slow-run", "")
	a := h.sendBox("a", "mem:10", "sleep 600", 0.1)
	// Not before "docker run" itself is under way: the file says running first.
	h.until("it is being run", h.inRun)
	h.killSupervisors()
	h.until("over", func() bool { return h.raw(a.Name).State == stateEnded })
	h.until("the dispatcher leaves", func() bool { return h.dispatcher() == 0 })
	h.remove("slow-run")
	h.until("the container appears", func() bool { return h.has(a.Name) })
	k := h.send("k", h.hold("k"), 0.1)
	h.until("it is killed", func() bool { return !h.up(a.Name) })
	h.release("k")
	h.succeeded(k.Name)
	if _, err := h.Clean(true); err != nil || h.has(a.Name) {
		t.Fatal("clean left it: ", err)
	}
}

// A container of this queue with no job at all is removed by clean, and one of
// another store on the same Mac is not this one's.
func TestAContainerWithoutAJob(t *testing.T) {
	h := newRig(t).containers()
	run := func(name, label string) {
		c := exec.Command(filepath.Join(h.dir, "docker"), "run", "-d", "--name", name, "--label", jobLabel+"=p", "--label", queueLabel+"="+label, "-v", h.dir+":/app", "mem:1", "sleep", "600")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	other := Store{Dir: filepath.Join(h.dir, "other")}
	if other.label() == h.label() {
		t.Fatal("two stores share a label")
	}
	run("gone-1", h.label())
	run("theirs-1", other.label())
	if _, err := h.Clean(false); err != nil {
		t.Fatal(err)
	}
	if h.has("gone-1") || !h.has("theirs-1") || !h.up("theirs-1") {
		t.Fatal(h.has("gone-1"), h.has("theirs-1"))
	}
}

func TestAContainerThatIsNotOursIsLeftAlone(t *testing.T) {
	h := newRig(t).containers()
	j := h.reserveBox("p", "mem:1", nil)
	c := exec.Command(filepath.Join(h.dir, "docker"), "run", "-d", "--name", j.Name, "--label", jobLabel+"=p", "--label", "tentacles.box=1", "-v", h.dir+":/app", "mem:1", "sh", "-c", "echo theirs")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	h.queueBox(j, "echo mine", 0.1)
	got := h.ended(j.Name)
	if !strings.HasPrefix(got.Result, "failed: Conflict") || strings.Contains(h.output(j.Name), "theirs\n") || !h.has(j.Name) {
		t.Fatal(got.Result, h.output(j.Name), h.has(j.Name))
	}
	cancelContainer(h.Store, got)
}

func TestImagesArePrunedWithoutTheLock(t *testing.T) {
	h := newRig(t).containers()
	a := h.send("a", h.hold("a"), 0.1)
	h.until("it runs", func() bool { return h.raw(a.Name).State == stateRunning })
	h.write("slow-image", "")
	done := make(chan error)
	go func() { _, err := h.Clean(false); done <- err }()
	worst := time.Duration(0)
	for over := false; !over; {
		at := time.Now()
		h.change(a.Name, func(*Job) error { return nil })
		worst = max(worst, time.Since(at))
		select {
		case <-done:
			over = true
		case <-time.After(20 * time.Millisecond):
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, "pruned")); err != nil || worst > time.Second {
		t.Fatal("another command waited", worst, err)
	}
	h.release("a")
	h.ended(a.Name)
}

// With the projects on a volume of their own, the smaller room counts.
func TestTheProjectsVolumeCounts(t *testing.T) {
	h := newRig(t)
	h.write("disk-projects", "900000000")
	j := h.send("p", "true", 0.1)
	if j.State != stateWaiting || j.Why != "less than 1 GB of disk is free" {
		t.Fatalf("%+v", j)
	}
	h.remove("disk-projects")
	h.succeeded(j.Name)
}

func TestRoomIsHeldOnlyForWhatFitsTheMacToo(t *testing.T) {
	r := boxes(map[string]boxUse{"old": use(300)})
	r.Others["old"], r.Memory, r.BoxMemory = true, 1000*mib, 3840*mib
	big, small := boxWaiting("big", 1500, 0), waiting("small", 100, time.Minute)
	if p := decide([]*Job{big, small}, r, t0.Add(time.Hour)); names(p.Start) != "small" {
		t.Fatalf("start %q: %s", names(p.Start), small.Why)
	}
}

// What containers were promised is charged to the Mac only as far as their
// machine can still grow.
func TestPromisesAreBoundedByWhatTheMachineCanGrow(t *testing.T) {
	grown := func() room {
		r := boxes(map[string]boxUse{"a": use(300)})
		r.Memory, r.BoxMemory = 1900*mib, 3840*mib
		r.BoxTotal, r.Engine = 4096*mib, 4200*mib
		return r
	}
	if p := decide([]*Job{boxRunning("a", 1200, 0), boxWaiting("b", 1200, 0)}, grown(), t0); names(p.Start) != "b" {
		t.Fatal("charged for memory the machine already has")
	}
	if p := decide([]*Job{boxRunning("a", 1200, 0), waiting("c", 1500, 0)}, grown(), t0); names(p.Start) != "c" {
		t.Fatal("a plain job was too")
	}
	r := grown()
	r.Engine = 3596 * mib // it can grow by 500 MiB more
	c := waiting("c", 1500, 0)
	if p := decide([]*Job{boxRunning("a", 1200, 0), c}, r, t0); len(p.Start) != 0 || c.Why != "needs 1.6 GB of memory, 1.5 GB are free" {
		t.Fatal(names(p.Start), c.Why)
	}
}

// Under the margin of the disk nothing goes on while anyone is awake.
func TestNoResumeForDiskUnderTheMargin(t *testing.T) {
	a, c := running("a", 100, 0), boxRunning("c", 100, time.Minute)
	turns, now := 0, t0.Add(time.Hour)
	for i := range 200 {
		r := boxes(map[string]boxUse{"c": use(50)})
		r.Used["a"], r.DiskFree = 50*mib, 595e6+int64(i%2)*10e6
		p := decide([]*Job{a, c}, r, now)
		now = now.Add(3 * time.Second)
		if p.Pause != nil {
			p.Pause.Paused, p.Pause.PausedAt = true, now
			turns++
		}
		if p.Resume != nil {
			p.Resume.Paused = false
			turns++
		}
	}
	if turns != 1 {
		t.Fatal(turns, "pauses and resumes")
	}
}

// A command that hangs holds up its own jobs, never the plain ones.
func TestHangingSoftwareDelaysNoPlainJob(t *testing.T) {
	for name, keep := range map[string]func(h rig){
		"a finished job's container": func(h rig) { h.ended(h.sendBox("f", "mem:10", "exit 1", 0.1).Name) },
		"a container job in line": func(h rig) {
			h.write("down", "")
			h.write("broken", "")
			h.sendBox("f", "mem:10", "true", 0.1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRig(t).containers()
			keep(h)
			h.write("hang", "")
			h.remove("down")
			a := h.send("a", h.hold("a"), 0.1)
			h.until("it runs", func() bool { return h.job(a.Name).Result == "running" })
			time.Sleep(time.Second)
			at := time.Now()
			h.succeeded(h.send("b", "true", 0.1).Name)
			if took := time.Since(at); took > 8*time.Second {
				t.Error("a plain job took", took)
			}
			h.remove("hang")
			h.release("a")
			h.ended(a.Name)
			h.killCommands()
		})
	}
}

func TestTheResultIsSavedBeforeTheContainerGoes(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:10", "echo done", 0.1)
	h.succeeded(a.Name)
	h.until("removed", func() bool { return !h.has(a.Name) })
	saved, err := os.ReadFile(filepath.Join(h.dir, "at-rm", a.Name))
	if err != nil || !strings.Contains(string(saved), `"result":"succeeded"`) {
		t.Fatal(string(saved), err)
	}
}

func TestTheSoftwareIsStartedNeitherWhileStoppedNorTwice(t *testing.T) {
	h := newRig(t).containers()
	h.write("down", "")
	h.write("broken", "")
	h.write("open", "")
	s := h.Store
	s.engine = &engineState{}
	s.wake("fake")
	time.Sleep(500 * time.Millisecond)
	if h.checks() != 0 {
		t.Fatal("started while stopped")
	}
	h.remove("open")
	h.reserveBox("a", "mem:1", nil)
	h.reserveBox("b", "mem:1", nil)
	s.wake("fake")
	time.Sleep(500 * time.Millisecond)
	if got := h.checks(); got != 1 {
		t.Fatal("checks in two minutes:", got)
	}
}

func TestAHangingCheckIsKilledWithWhatItStarted(t *testing.T) {
	old := checkLimit
	checkLimit = time.Second
	defer func() { checkLimit = old }()
	h := newRig(t)
	h.extension("slow", "check() { sleep 60 & echo $! >'"+h.dir+"/child'; wait; }\n")
	if err := h.startEngine("slow"); err == nil {
		t.Fatal("no error")
	}
	b, err := os.ReadFile(filepath.Join(h.dir, "child"))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	h.until("its child is gone", func() bool { s := processState(pid); return s == "" || s == "Z" })
}

func TestTheCommandMustBeAnExecutableFile(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	os.WriteFile(plain, nil, 0o600)
	for _, body := range []string{"echo docker", "echo /a; echo /b", "echo /tmp", "echo /no/such/file", "echo '" + plain + "'", ":"} {
		s := Store{Dir: t.TempDir()}
		os.MkdirAll(s.extensionsDir(), 0o700)
		os.WriteFile(filepath.Join(s.extensionsDir(), "x.sh"), []byte("containers() { "+body+"; }\n"), 0o600)
		if sup, ok := s.supplier(); ok {
			t.Errorf("%q: accepted %q", body, sup.Bin)
		}
	}
}

func TestMoreMemoryThanContainersHaveIsRefusedAtReserve(t *testing.T) {
	h := newRig(t).containers()
	h.write("memory", strconv.Itoa(16<<30))
	_, err := h.ReserveImage("p", "mem:1", 5<<30, nil)
	if err == nil || !strings.Contains(err.Error(), "of memory for jobs") {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(h.Dir, "jobs")); len(left) != 0 {
		t.Fatal("a place was taken")
	}
}

// The services left out of a job's processes are those of the software that
// runs containers, found from its command.
func TestTheSharedAppComesFromTheCommand(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "Boxes.app", "Contents", "bin", "docker")
	os.MkdirAll(filepath.Dir(real), 0o700)
	os.WriteFile(real, []byte("#!/bin/sh\n"), 0o700)
	link := filepath.Join(dir, "docker")
	os.Symlink(real, link)
	alone := filepath.Join(dir, "alone")
	os.WriteFile(alone, []byte("#!/bin/sh\n"), 0o700)
	for name, c := range map[string]struct{ script, want string }{
		"through a link":   {"containers() { echo '" + link + "'; }\n", filepath.Join(dir, "Boxes.app") + "/"},
		"no app around it": {"containers() { echo '" + alone + "'; }\n", ""},
		"none yet":         {"check() { :; }\n", "/Applications/OrbStack.app/"},
	} {
		s := Store{Dir: t.TempDir()}
		os.MkdirAll(s.extensionsDir(), 0o700)
		os.WriteFile(filepath.Join(s.extensionsDir(), "x.sh"), []byte(c.script), 0o600)
		if got := s.shared(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		os.WriteFile(filepath.Join(s.extensionsDir(), "x.sh"), []byte("check() { :; }\n"), 0o600)
		if got := s.shared(); got != c.want {
			t.Errorf("%s: looked up twice", name)
		}
	}
}

func TestAContainerJobSaysStartingUntilItsContainerIsThere(t *testing.T) {
	h := newRig(t).containers()
	h.write("slow-run", "")
	a := h.sendBox("a", "mem:10", h.hold("a"), 0.1)
	h.until("it is being run", func() bool { return h.raw(a.Name).State == stateRunning })
	if got := h.job(a.Name); got.status() != "starting" || got.Result != "running" {
		t.Fatal(got.status(), got.Result)
	}
	h.remove("slow-run")
	h.until("running", func() bool { return h.job(a.Name).status() == "running" })
	h.release("a")
	h.succeeded(a.Name)
}

func TestALongStateDoesNotWidenTheList(t *testing.T) {
	h := newRig(t).containers()
	j := h.reserveBox("p", "mem:1", nil)
	if err := h.change(j.Name, func(x *Job) error {
		x.State, x.Result, x.Command = stateEnded, "failed: "+strings.Repeat("x", 300), []string{"true"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var list bytes.Buffer
	if err := h.Print(&list); err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(list.String()) {
		if len([]rune(line)) > 160 {
			t.Fatal(line)
		}
	}
	if !strings.Contains(list.String(), "failed: xxx") || !strings.Contains(list.String(), "…") {
		t.Fatal(list.String())
	}
}
