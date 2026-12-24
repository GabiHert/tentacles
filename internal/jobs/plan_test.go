package jobs

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)

const mib = 1 << 20

func waiting(name string, memory int64, after time.Duration) *Job {
	return &Job{Name: name, State: stateWaiting, Queued: t0.Add(after), NeedMemory: memory * mib}
}

func running(name string, memory int64, after time.Duration) *Job {
	return &Job{Name: name, State: stateRunning, Started: t0.Add(after), NeedMemory: memory * mib}
}

func roomy(used map[string]int64) room {
	if used == nil {
		used = map[string]int64{}
	}
	for k, v := range used {
		used[k] = v * mib
	}
	return room{Memory: 3000 * mib, DiskFree: 10e9, CPUs: 8, Used: used}
}

func names(jobs []*Job) string {
	var s []string
	for _, j := range jobs {
		s = append(s, j.Name)
	}
	return strings.Join(s, " ")
}

func TestStartsEverythingThatFits(t *testing.T) {
	big := waiting("big", 2500, 1)
	jobs := []*Job{waiting("d", 800, 3), big, waiting("a", 1000, 0), waiting("c", 900, 2)}
	p := decide(jobs, roomy(nil), t0.Add(time.Minute))
	if names(p.Start) != "a c d" || big.Why != "needs 2.6 GB of memory, 2.1 GB are free" {
		t.Fatal(names(p.Start), big.Why)
	}
	// Nobody passes one that waited its share.
	small := waiting("small", 100, 9*time.Minute)
	p = decide([]*Job{running("a", 1000, 0), big, small}, roomy(map[string]int64{"a": 500}), t0.Add(holdAfter+time.Second))
	if len(p.Start) != 0 || small.Why != "room is held for big, which has waited longer" {
		t.Fatal(names(p.Start), small.Why)
	}
}

func TestAJobLargerThanTheMacRunsAlone(t *testing.T) {
	if p := decide([]*Job{waiting("a", 9000, 0)}, roomy(nil), t0); names(p.Start) != "a" {
		t.Fatalf("%+v", p)
	}
}

func TestOneJobPerCore(t *testing.T) {
	r := roomy(nil)
	r.CPUs = 2
	c := waiting("c", 100, 2)
	if p := decide([]*Job{waiting("a", 100, 0), waiting("b", 100, 1), c}, r, t0); names(p.Start) != "a b" || c.Why != "2 jobs already run, one per core" {
		t.Fatal(names(p.Start), c.Why)
	}
}

func TestDiskKeepsItsFloor(t *testing.T) {
	r := roomy(nil)
	r.DiskFree = 9e8
	j := waiting("a", 100, 0)
	// Even alone: there is no room to write anything.
	if p := decide([]*Job{j}, r, t0); len(p.Start) != 0 || j.Why != "less than 1 GB of disk is free" {
		t.Fatal(names(p.Start), j.Why)
	}
}

func TestPausesTheNewestAndResumes(t *testing.T) {
	a, b := running("a", 1000, 0), running("b", 1000, time.Minute)
	jobs := []*Job{b, a}
	if p := decide(jobs, roomy(map[string]int64{"a": 1600, "b": 1390}), t0); p.Pause != b || p.Resume != nil {
		t.Fatalf("%+v", p)
	}
	b.Paused = true
	if p := decide(jobs, roomy(map[string]int64{"a": 1600, "b": 1390}), t0); p.Pause != nil || p.Resume != nil {
		t.Fatalf("a runs alone: %+v", p)
	}
	if p := decide([]*Job{b}, roomy(map[string]int64{"b": 1390}), t0); p.Resume != b {
		t.Fatalf("left paused: %+v", p)
	}
	// Even with the disk almost full, the last one is never left paused.
	r := roomy(map[string]int64{"b": 100})
	r.DiskFree = 1e8
	if p := decide([]*Job{b}, r, t0); p.Resume != b {
		t.Fatalf("left paused: %+v", p)
	}
	b.Paused = false
	if p := decide([]*Job{b}, r, t0); p.Pause != nil {
		t.Fatal("paused with nobody else to help")
	}
	// Critical pressure is enough, whatever the figures say.
	r = roomy(map[string]int64{"a": 10, "b": 10})
	r.Pressed = true
	if p := decide([]*Job{a, b}, r, t0); p.Pause != b {
		t.Fatalf("%+v", p)
	}
}

// A job of an older version is counted and never paused.
func TestAnOlderJobIsLeftAlone(t *testing.T) {
	old := running("old", 0, time.Minute)
	old.legacy = true
	a := running("a", 1000, 0)
	if p := decide([]*Job{a, old}, roomy(map[string]int64{"a": 1600, "old": 1390}), t0); p.Pause != a {
		t.Fatalf("%+v", p)
	}
	j := waiting("w", 1200, 0)
	if p := decide([]*Job{old, j}, roomy(map[string]int64{"old": 2000}), t0); len(p.Start) != 0 {
		t.Fatal("its memory is not counted")
	}
}

func TestPausedGoesOnAfterAWhile(t *testing.T) {
	a, b := running("a", 1000, 0), running("b", 1000, time.Minute)
	b.Paused, b.PausedAt = true, t0
	r := roomy(map[string]int64{"a": 1500, "b": 1200})
	if p := decide([]*Job{a, b}, r, t0.Add(time.Second)); p.Resume != nil {
		t.Error("too soon")
	}
	if p := decide([]*Job{a, b}, r, t0.Add(longPause+time.Second)); p.Resume != b {
		t.Error("left paused")
	}
}

func TestOutsideProcessesTakeTheirShare(t *testing.T) {
	// 8 GiB, a fifth or 2 GiB kept, and 1 GiB taken by what is no job.
	if got := jobsMemory(8<<30, 1<<30); got != 5<<30 {
		t.Error(got)
	}
	if got := jobsMemory(32<<30, 0); got != 32<<30-(32<<30)/5 {
		t.Error(got)
	}
	if got := jobsMemory(4<<30, 3<<30); got != minMemory {
		t.Error(got)
	}
	if firstMemory(1<<30) != 512*mib || firstMemory(5<<30) != 1<<30 || firstMemory(30<<30) != 2<<30 {
		t.Error(firstMemory(1<<30), firstMemory(5<<30), firstMemory(30<<30))
	}
}

func TestLearnsWhatARunThatSucceededTook(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	j := Job{Project: "p", Command: []string{"a"}, PeakMemory: 1000 * mib, Result: "succeeded"}
	s.learn(j)
	if m := s.expect(j, 1); m != 1200*mib {
		t.Error(m / mib)
	}
	if m := s.expect(Job{Project: "p", Command: []string{"b"}}, 1); m != 1200*mib {
		t.Error("a new command starts from its project", m/mib)
	}
	j.PeakMemory, j.Result = 20*mib, "failed (exit code 1)"
	s.learn(j)
	if m := s.expect(j, 1); m != 1200*mib {
		t.Error("a run that failed taught something", m/mib)
	}
}
