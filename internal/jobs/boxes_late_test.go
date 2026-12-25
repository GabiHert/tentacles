//go:build darwin

package jobs

// Container jobs when things are slow or cross each other: a job that is just
// starting, software that takes its time, and a container that comes late.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A job that starts between the look at its lock and the reading of its file
// is not an interrupted one.
func TestAJobThatJustStartedIsNotInterrupted(t *testing.T) {
	h := newRig(t)
	j := h.reserve("p", nil)
	var lock *os.File
	s := h.Store
	s.looked = func() {
		if lock != nil {
			return
		}
		lock, _ = os.OpenFile(h.alivePath(j.Name), os.O_CREATE|os.O_RDWR, 0o600)
		syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		h.change(j.Name, func(x *Job) error { x.State, x.Started = stateRunning, time.Now(); return nil })
	}
	got, err := s.get(j.Name)
	if err != nil || got.Result != "running" {
		t.Fatal(got.Result, err)
	}
	lock.Close()
}

// Software that takes its time to answer is not down: a container job is not
// told so, and nothing is started for it.
func TestSlowSoftwareIsNotDown(t *testing.T) {
	h := newRig(t).containers()
	h.write("slow-stats", "")
	// Every answer takes longer than the dispatcher waits for one.
	k := h.sendBox("k", "mem:10", h.hold("k"), 0.1)
	h.until("it runs", func() bool { return h.has(k.Name) })
	b := h.reserveBox("b", "bad", nil)
	if _, err := h.Queue(b.Name, []string{"true"}, 0, Options{Wait: true}); err == nil || !strings.Contains(err.Error(), "pull access denied") {
		t.Error("run answered before the image was tried: ", err)
	}
	h.release("k")
	h.succeeded(k.Name)
	if h.checks() != 0 {
		t.Fatal("checks:", h.checks())
	}
}

func TestSilenceAndErrorsAreDown(t *testing.T) {
	old, oldSilence := patience, silence
	patience, silence = 50*time.Millisecond, 500*time.Millisecond
	defer func() { patience, silence = old, oldSilence }()
	h := newRig(t).containers()
	g := &engineState{}
	ask := func() answered {
		_, got := g.ask(filepath.Join(h.dir, "docker"), h.label(), nil)
		return got
	}
	h.write("hang", "")
	if got := ask(); got != asking {
		t.Fatal("down at once:", got)
	}
	time.Sleep(600 * time.Millisecond)
	if got := ask(); got != down {
		t.Fatal("silent for long, and not down:", got)
	}
	g = &engineState{}
	h.remove("hang")
	h.write("down", "")
	patience = 5 * time.Second
	if got := ask(); got != down {
		t.Fatal("an error is an answer:", got)
	}
}

func TestAskingSaysNothingNew(t *testing.T) {
	a, b := boxRunning("a", 700, 0), boxWaiting("b", 100, time.Minute)
	b.Why = "what it said"
	r := room{Memory: 6000 * mib, DiskFree: 50e9, CPUs: 8, Used: map[string]int64{}, BoxAsking: true}
	p := decide([]*Job{a, b}, r, t0.Add(time.Hour))
	if len(p.Start) != 0 || len(p.Caps) != 0 || p.Pause != nil || b.Why != "what it said" {
		t.Fatalf("%+v %q", p, b.Why)
	}
}

// Only what the software itself takes says how much its machine can still
// grow.
func TestOnlyTheSoftwaresOwnMemoryBoundsThePromises(t *testing.T) {
	h := newRig(t).containers()
	app := filepath.Join(h.dir, "Boxes.app")
	docker := filepath.Join(app, "docker")
	os.MkdirAll(app, 0o755)
	os.WriteFile(docker, []byte("#!/bin/sh\nexec '"+filepath.Join(h.dir, "docker")+"' \"$@\"\n"), 0o755)
	h.extension("fake", "containers() { echo '"+docker+"'; }\ncheck() { :; }\ninstall() { :; }\n")
	real, err := filepath.EvalSymlinks(app)
	if err != nil {
		t.Fatal(err)
	}
	h.write("memory", strconv.Itoa(16<<30))
	h.write("processes", real+"/vm 100\n/usr/bin/other 4000\n")
	a := h.sendBox("a", "mem:10", h.hold("a"), 3.1)
	h.until("it runs", func() bool { return h.has(a.Name) })
	// 9000 MiB are free of other things, and the container may still take
	// 3000 of them.
	b := h.send("b", "true", 8.4)
	if b.State != stateWaiting {
		t.Fatal("started into what the container was promised: ", b.State)
	}
	h.release("a")
	h.succeeded(a.Name)
	h.succeeded(b.Name)
}

func TestALargeContainerJobGetsItsTurn(t *testing.T) {
	r := boxes(nil)
	r.Memory = 1400 * mib
	r.Used["s"] = 50 * mib
	big := boxWaiting("big", 1500, 0)
	p := decide([]*Job{running("s", 100, 0), big, waiting("next", 100, time.Minute)}, r, t0.Add(3*time.Hour))
	if len(p.Start) != 0 {
		t.Fatalf("others still pass it: %q", names(p.Start))
	}
}

// A supervisor that dies while its container is made leaves the dispatcher
// waiting a while for it, with nobody asking anything.
func TestTheDispatcherWaitsForAContainerBeingMade(t *testing.T) {
	h := newRig(t).containers()
	h.write("slow-run", "")
	a := h.sendBox("a", "mem:10", "sleep 600", 0.1)
	// Not before "docker run" itself is under way: the file says running first.
	h.until("it is being run", h.inRun)
	h.killSupervisors()
	h.until("over", func() bool { return h.raw(a.Name).State == stateEnded })
	time.Sleep(time.Second)
	if h.dispatcher() == 0 {
		t.Fatal("the dispatcher left")
	}
	h.remove("slow-run")
	h.until("the container appears", func() bool { return h.has(a.Name) })
	h.until("it is killed", func() bool { return !h.up(a.Name) })
	h.until("the dispatcher leaves", func() bool { return h.dispatcher() == 0 })
}

func TestCleanRemovesContainersWithoutTheLock(t *testing.T) {
	h := newRig(t).containers()
	f := h.sendBox("f", "mem:10", "exit 1", 0.1)
	h.ended(f.Name)
	a := h.send("a", h.hold("a"), 0.1)
	h.until("it runs", func() bool { return h.raw(a.Name).State == stateRunning })
	h.until("the finished one stays", func() bool { return h.has(f.Name) })
	h.write("slow-rm", "")
	done := make(chan error)
	go func() { _, err := h.Clean(false); done <- err }()
	worst := time.Duration(0)
	var err error
	for over := false; !over; {
		at := time.Now()
		h.change(a.Name, func(*Job) error { return nil })
		worst = max(worst, time.Since(at))
		select {
		case err = <-done:
			over = true
		case <-time.After(20 * time.Millisecond):
		}
	}
	if err != nil || h.has(f.Name) || worst > time.Second {
		t.Fatal(err, h.has(f.Name), "another command waited", worst)
	}
	if _, err := h.load(f.Name); err == nil {
		t.Error("the finished job is still listed")
	}
	h.release("a")
	h.ended(a.Name)
}

// Cancelling does not wait for docker to add up sizes.
func TestCancelDoesNotAskForSizes(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:10", "sleep 600", 0.1)
	h.until("it runs", func() bool { return h.has(a.Name) && h.up(a.Name) })
	h.write("no-size", "")
	cancelContainer(h.Store, h.raw(a.Name))
	h.until("it is killed", func() bool { return !h.up(a.Name) })
	h.remove("no-size")
}

// The room held for a container job that has waited stays held while its
// software is being asked, and goes only when the software is down.
func TestRoomStaysHeldWhileAsking(t *testing.T) {
	line := func(r room) (big, small *Job, started string) {
		big, small = boxWaiting("big", 1500, 0), waiting("small", 100, 9*time.Minute)
		big.Why = "what it said"
		p := decide([]*Job{running("s", 100, 0), big, small}, r, t0.Add(holdAfter+time.Second))
		return big, small, names(p.Start)
	}
	r := room{Memory: 6000 * mib, DiskFree: 50e9, CPUs: 8, Used: map[string]int64{"s": 50 * mib}, BoxAsking: true}
	big, small, started := line(r)
	if started != "" || small.Why != "room is held for big, which has waited longer" || big.Why != "what it said" {
		t.Fatalf("started %q, small %q, big %q", started, small.Why, big.Why)
	}
	r.BoxAsking, r.BoxDown = false, "waiting for Acme to answer"
	if _, small, started := line(r); started != "small" {
		t.Fatalf("held for a job that cannot start: %q %q", started, small.Why)
	}
}
