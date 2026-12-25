package jobs

// The rules for container jobs, alone and beside plain ones.

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

func boxed(j *Job) *Job {
	j.Image, j.NeedDisk = "i", 1e8
	return j
}

func boxWaiting(name string, memory int64, after time.Duration) *Job {
	return boxed(waiting(name, memory, after))
}

func boxRunning(name string, memory int64, after time.Duration) *Job {
	j := boxed(running(name, memory, after))
	j.Cap = 3000 * mib
	return j
}

func use(m int64) boxUse { return boxUse{Memory: m * mib} }

// boxes is a room with 3000 MiB for containers and plenty for the Mac itself.
func boxes(used map[string]boxUse) room {
	if used == nil {
		used = map[string]boxUse{}
	}
	return room{Memory: 20000 * mib, DiskFree: 10e9, CPUs: 8, Used: map[string]int64{},
		BoxMemory: 3000 * mib, BoxCPUs: 8, Box: used, Others: map[string]bool{}, Images: map[string]bool{"i": true}}
}

func TestContainersStartWhatFits(t *testing.T) {
	big := boxWaiting("big", 2500, 1)
	p := decide([]*Job{boxWaiting("d", 800, 3), big, boxWaiting("a", 1000, 0), boxWaiting("c", 900, 2)}, boxes(nil), t0.Add(time.Minute))
	if names(p.Start) != "a c d" || big.Why != "needs 2.6 GB of memory for containers, 2.1 GB are free" {
		t.Fatal(names(p.Start), big.Why)
	}
	small := boxWaiting("small", 100, 9*time.Minute)
	p = decide([]*Job{boxRunning("a", 1000, 0), big, small}, boxes(map[string]boxUse{"a": use(500)}), t0.Add(holdAfter+time.Second))
	if len(p.Start) != 0 || small.Why != "room is held for big, which has waited longer" {
		t.Fatal(names(p.Start), small.Why)
	}
}

func TestCountsOtherPeoplesContainers(t *testing.T) {
	j := boxWaiting("a", 1200, 0)
	with := func(m int64) room {
		r := boxes(map[string]boxUse{"old": use(m)})
		r.Others["old"] = true
		return r
	}
	if p := decide([]*Job{j}, with(2000), t0); len(p.Start) != 0 || len(p.Caps) != 0 || p.Pause != nil {
		t.Fatalf("%+v", p)
	}
	p := decide([]*Job{j}, with(100), t0)
	if names(p.Start) != "a" || p.Caps["a"] == 0 || p.Caps["old"] != 0 || p.Caps["a"] > (3000-100)*mib {
		t.Fatalf("%+v", p)
	}
}

func TestContainerDiskIsAHardLimit(t *testing.T) {
	a, b := boxWaiting("a", 100, 0), boxWaiting("b", 100, 1)
	b.Image = "missing"
	r := boxes(nil)
	r.DiskFree = 1.5e9
	p := decide([]*Job{a, b}, r, t0)
	if names(p.Start) != "a" || !p.Reclaim || !strings.Contains(b.Why, "disk") {
		t.Fatalf("%+v %s", p, b.Why)
	}
}

func TestAContainerJobLargerThanTheRoomRunsAlone(t *testing.T) {
	if p := decide([]*Job{boxWaiting("a", 9000, 0)}, boxes(nil), t0); names(p.Start) != "a" || p.Caps["a"] != 3000*mib {
		t.Fatalf("%+v", p)
	}
}

func TestContainerPausesTheNewestAndResumes(t *testing.T) {
	a, b := boxRunning("a", 1000, 0), boxRunning("b", 1000, time.Minute)
	jobs := []*Job{b, a}
	full := map[string]boxUse{"a": use(1600), "b": use(1390), "old": {}}
	if p := decide(jobs, boxes(full), t0); p.Pause != b || p.Resume != nil {
		t.Fatalf("%+v", p)
	}
	b.Paused = true
	delete(full, "old")
	if p := decide(jobs, boxes(full), t0); p.Pause != nil || p.Resume != nil {
		t.Fatalf("a runs alone: %+v", p)
	}
	delete(full, "a")
	if p := decide([]*Job{b}, boxes(full), t0); p.Resume != b {
		t.Fatalf("left paused: %+v", p)
	}
	r := boxes(map[string]boxUse{"b": use(100)})
	r.DiskFree = 1e8
	if p := decide([]*Job{b}, r, t0); p.Resume != b || !p.Reclaim {
		t.Fatalf("left paused: %+v", p)
	}
	b.Paused = false
	if p := decide([]*Job{b}, r, t0); p.Pause != nil {
		t.Fatal("paused with nobody else to help")
	}
}

func TestAContainerJobThatCannotFitHoldsNobody(t *testing.T) {
	big, small := boxWaiting("big", 100, 0), boxWaiting("small", 100, time.Minute)
	big.NeedDisk = 40e9
	later := t0.Add(time.Hour)
	r := boxes(map[string]boxUse{"old": use(100)})
	r.Others["old"] = true
	if p := decide([]*Job{big, small}, r, later); names(p.Start) != "small" {
		t.Fatalf("%s: %s", names(p.Start), small.Why)
	}
	if p := decide([]*Job{big, small, boxRunning("a", 100, 0)}, boxes(map[string]boxUse{"a": {}}), later); len(p.Start) != 0 {
		t.Fatal(names(p.Start))
	}
	if p := decide([]*Job{big, small}, boxes(nil), later); names(p.Start) != "big" || !p.Reclaim {
		t.Fatal(names(p.Start))
	}
}

func TestAContainerThatStays(t *testing.T) {
	db := map[string]boxUse{"db": use(1200)}
	j := boxWaiting("a", 3000, 0)
	if p := decide([]*Job{j}, boxes(db), t0); names(p.Start) != "a" || p.Caps["a"] != 1500*mib {
		t.Fatalf("%+v %s", p, j.Why)
	}
	b := boxRunning("b", 1000, 0)
	b.Paused, db["b"] = true, use(1450)
	if p := decide([]*Job{b}, boxes(db), t0); p.Resume != b {
		t.Fatal("left paused beside a database")
	}
	r := boxes(map[string]boxUse{"old": use(1200), "b": use(1450)})
	r.Others["old"] = true
	b.PausedAt = t0
	if p := decide([]*Job{b}, r, t0.Add(time.Second)); p.Resume != nil {
		t.Error("too soon")
	}
	if p := decide([]*Job{b}, r, t0.Add(longPause+time.Second)); p.Resume != b {
		t.Error("left paused")
	}
}

func TestNoLimitBelowWhatAContainerUses(t *testing.T) {
	a := boxRunning("a", 500, 0)
	p := decide([]*Job{a}, boxes(map[string]boxUse{"a": use(1800), "db": use(1100)}), t0)
	if p.Caps["a"] < 1900*mib {
		t.Fatal(p.Caps["a"] / mib)
	}
}

func TestOneContainerPauseAtATime(t *testing.T) {
	var jobs []*Job
	used := map[string]boxUse{}
	for i, name := range []string{"a", "b", "c", "d"} {
		jobs = append(jobs, boxRunning(name, 900, time.Duration(i)*time.Minute))
		used[name] = use(740)
	}
	now := t0.Add(time.Hour)
	p := decide(jobs, boxes(used), now)
	if p.Pause != jobs[3] {
		t.Fatalf("%+v", p)
	}
	jobs[3].Paused, jobs[3].PausedAt = true, now
	if p := decide(jobs, boxes(used), now.Add(time.Minute)); p.Pause != nil {
		t.Fatalf("paused %s too", p.Pause.Name)
	}
	r := boxes(used)
	r.Pressed = true
	if p := decide(jobs, r, now.Add(time.Second)); p.Pause != nil {
		t.Fatal("did not wait to see whether the first was enough")
	}
	if p := decide(jobs, r, now.Add(time.Minute)); p.Pause != jobs[2] {
		t.Fatal("macOS is short, and nothing was done")
	}
}

func TestAStartingContainerCountsAsTheNewest(t *testing.T) {
	a, b := boxRunning("a", 700, 0), boxRunning("b", 700, 0)
	b.State = stateStarting
	if p := decide([]*Job{a, b}, boxes(map[string]boxUse{"a": use(2950), "b": {}}), t0); p.Pause != nil {
		t.Fatal("paused the older one: " + p.Pause.Name)
	}
	// While its image downloads, it is not there to be waited for.
	c := boxRunning("c", 100, time.Minute)
	used := map[string]boxUse{"a": use(2900), "c": use(50)}
	if p := decide([]*Job{b, a, c}, boxes(used), t0); p.Pause != c {
		t.Fatalf("a long download blocks pausing: %+v", p)
	}
}

func TestAContainerMayOutgrowItsEstimate(t *testing.T) {
	a, b := boxRunning("a", 768, 0), boxRunning("b", 128, time.Minute)
	b.Cap = 1500 * mib
	used := map[string]boxUse{"a": use(100), "b": use(1400)}
	if p := decide([]*Job{a, b}, boxes(used), t0); p.Caps["b"] < 2600*mib || p.Pause != nil {
		t.Fatalf("limit %d, pause %v, with half of it free", p.Caps["b"]/mib, p.Pause)
	}
	used["a"] = use(1400)
	if p := decide([]*Job{a, b}, boxes(used), t0); p.Pause != b {
		t.Fatalf("left to reach its limit: %+v", p)
	}
	b.Paused, b.PausedAt, b.Cap = true, t0, 1500*mib
	if p := decide([]*Job{a, b}, boxes(used), t0.Add(time.Minute)); p.Resume != nil {
		t.Fatal("resumed with no more room than before")
	}
	delete(used, "a")
	if p := decide([]*Job{b}, boxes(used), t0.Add(time.Minute)); p.Resume != b {
		t.Fatal("left paused with the Mac free")
	}
}

func TestAContainerWithinWhatItAskedForIsNotPaused(t *testing.T) {
	a, b := boxRunning("a", 1500, 0), boxRunning("b", 1500, time.Minute)
	b.Asked, b.Cap = 1500*mib, 1500*mib
	used := map[string]boxUse{"a": use(1400), "b": use(1430)}
	if p := decide([]*Job{a, b}, boxes(used), t0); p.Pause != nil {
		t.Fatal("paused though both fit")
	}
	b.Asked = 0
	if p := decide([]*Job{a, b}, boxes(used), t0); p.Pause != b || !p.Near {
		t.Fatalf("%+v", p)
	}
}

// Both kinds wait in one line: the order, the held room and the cores are
// shared, and a container job must fit in the Mac's room too.
func TestOneLineForBothKinds(t *testing.T) {
	r := boxes(nil)
	r.Memory = 3000 * mib
	plain, box := waiting("plain", 2000, 0), boxWaiting("box", 1500, 1)
	p := decide([]*Job{box, plain}, r, t0)
	if names(p.Start) != "plain" || box.Why != "needs 1.6 GB of memory, 1.0 GB are free" {
		t.Fatal(names(p.Start), box.Why)
	}
	plain, box = waiting("plain", 2000, 1), boxWaiting("box", 1500, 0)
	if p := decide([]*Job{plain, box}, r, t0); names(p.Start) != "box" || !strings.Contains(plain.Why, "1.6 GB are free") {
		t.Fatal(names(p.Start), plain.Why)
	}
	// What a running container was promised and does not use is not free; what
	// it uses is already outside the jobs, which the room has been cut by.
	running := boxRunning("c", 1500, 0)
	r = boxes(map[string]boxUse{"c": use(1000)})
	r.Memory = 2000 * mib
	plain = waiting("plain", 1600, 0)
	if p := decide([]*Job{running, plain}, r, t0); len(p.Start) != 0 {
		t.Fatal("started into what the container was promised")
	}
	plain = waiting("plain", 1500, 0)
	if p := decide([]*Job{running, plain}, r, t0); names(p.Start) != "plain" {
		t.Fatal(plain.Why)
	}
	// One job per core, of either kind.
	r = boxes(nil)
	r.CPUs = 2
	c := boxWaiting("c", 100, 2)
	if p := decide([]*Job{waiting("a", 100, 0), boxWaiting("b", 100, 1), c}, r, t0); names(p.Start) != "a b" || c.Why != "2 jobs already run, one per core" {
		t.Fatal(names(p.Start), c.Why)
	}
	// Room held for a plain job holds for containers, and the other way round.
	r = boxes(nil)
	r.Memory = 3000 * mib
	big, small := waiting("big", 2500, 0), boxWaiting("small", 100, 9*time.Minute)
	r.Used["a"] = 1000 * mib
	p = decide([]*Job{running2("a", 1000), big, small}, r, t0.Add(holdAfter+time.Second))
	if len(p.Start) != 0 || small.Why != "room is held for big, which has waited longer" {
		t.Fatal(names(p.Start), small.Why)
	}
}

func running2(name string, memory int64) *Job { return running(name, memory, 0) }

// Software that is down holds its own jobs back and nobody else's.
func TestContainersThatCannotStartHoldNothing(t *testing.T) {
	r := boxes(nil)
	r.BoxDown = "waiting for Acme to answer"
	box, plain := boxWaiting("box", 100, 0), waiting("plain", 100, time.Minute)
	p := decide([]*Job{box, plain}, r, t0.Add(time.Hour))
	if names(p.Start) != "plain" || box.Why != r.BoxDown {
		t.Fatal(names(p.Start), box.Why)
	}
}

// Each kind pauses for its own room, and both for a short disk.
func TestAKindIsPausedForItsOwnRoom(t *testing.T) {
	a, b := boxRunning("a", 1000, 0), boxRunning("b", 1000, time.Minute)
	c, d := running("c", 500, 2*time.Minute), running("d", 500, 3*time.Minute)
	r := boxes(map[string]boxUse{"a": use(1600), "b": use(1390)})
	r.Used = map[string]int64{"c": 100 * mib, "d": 100 * mib}
	if p := decide([]*Job{a, b, c, d}, r, t0); p.Pause != b {
		t.Fatalf("containers are full: %+v", p.Pause)
	}
	r = boxes(map[string]boxUse{"a": use(100), "b": use(100)})
	r.Memory = 1000 * mib
	r.Used = map[string]int64{"c": 500 * mib, "d": 490 * mib}
	a.Cap, b.Cap = 3000*mib, 3000*mib
	if p := decide([]*Job{a, b, c, d}, r, t0); p.Pause != d {
		t.Fatalf("the plain room is full: %+v", p.Pause)
	}
	r = boxes(map[string]boxUse{"a": use(100), "b": use(100)})
	r.DiskFree = diskShort - 1
	if p := decide([]*Job{a, b}, r, t0); p.Pause != b {
		t.Fatalf("short of disk: %+v", p.Pause)
	}
}

func TestContainerPressureDoesNotFlap(t *testing.T) {
	jobs, r := fourBoxes()
	r.Pressed = true
	if _, turns := boxSimulate(jobs, r, 200, func(_ *Job, m int64) int64 { return m }); turns > 3 || jobs[0].Paused {
		t.Fatalf("%d pauses and resumes in 10 minutes, the oldest paused: %t", turns, jobs[0].Paused)
	}
}

func TestContainerLimitsDoNotCreep(t *testing.T) {
	jobs, r := fourBoxes()
	peak, _ := boxSimulate(jobs, r, 200, func(_ *Job, m int64) int64 { return m + 40*mib })
	if peak > 3000*mib*112/100 {
		t.Fatalf("use reached %d of 3000 MiB", peak/mib)
	}
}

func fourBoxes() ([]*Job, room) {
	var jobs []*Job
	r := boxes(nil)
	for i, name := range []string{"a", "b", "c", "d"} {
		j := boxRunning(name, 700, time.Duration(i)*time.Minute)
		j.Cap = 700 * mib
		jobs, r.Box[name] = append(jobs, j), use(400)
	}
	return jobs, r
}

// boxSimulate runs the rules for a while. grow says how a running job's memory
// changes in a tick of 3 seconds; its limit holds it.
func boxSimulate(jobs []*Job, r room, ticks int, grow func(*Job, int64) int64) (peak int64, turns int) {
	now := t0.Add(time.Hour)
	for range ticks {
		var sum int64
		for _, j := range jobs {
			u := r.Box[j.Name]
			if !j.Paused {
				u.Memory = min(j.Cap, grow(j, u.Memory))
			}
			r.Box[j.Name] = u
			sum += u.Memory
		}
		peak = max(peak, sum)
		p := decide(jobs, r, now)
		for _, j := range jobs {
			if limit, ok := p.Caps[j.Name]; ok {
				j.Cap = limit
			}
		}
		if p.Pause != nil {
			p.Pause.Paused, p.Pause.PausedAt = true, now
			turns++
		}
		if p.Resume != nil {
			p.Resume.Paused = false
			turns++
		}
		now = now.Add(3 * time.Second)
	}
	return peak, turns
}

// mixed is one job of a random mix: what it grows to, how fast, what it was
// expected to need, how long it works, how it swings, and when it comes.
type mixed struct {
	goal, speed, need, work, swing int64
	older                          bool
	at                             int
}

type outcome struct {
	peak                 int64
	done, killed, paused int
}

// mix runs one mix of jobs from their arrival to their end.
func mix(ws []mixed) (o outcome) {
	r := boxes(nil)
	r.BoxMemory = 3840 * mib
	jobs, worked := map[string]*Job{}, map[string]int64{}
	name := func(i int) string { return string(rune('a' + i)) }
	now := t0.Add(time.Hour)
	for tick := range 4000 {
		for i, w := range ws {
			n := name(i)
			switch {
			case w.at != tick:
			case w.older:
				r.Others[n], r.Box[n] = true, use(50)
			default:
				jobs[n] = boxWaiting(n, w.need, 0)
				jobs[n].Queued = now.Add(time.Duration(i))
			}
		}
		var sum int64
		for _, u := range r.Box {
			sum += u.Memory
		}
		for i, w := range ws {
			n := name(i)
			u, there := r.Box[n]
			if !there {
				continue
			}
			j := jobs[n]
			if j != nil && j.Paused {
				o.paused++
				continue
			}
			goal := w.goal
			if w.swing > 0 && (worked[n]/w.swing)%2 == 1 {
				goal = w.goal / 3
			}
			next := min(goal*mib, u.Memory+w.speed*mib)
			if j != nil && next > j.Cap { // the kernel kills it
				o.killed++
				delete(jobs, n)
				delete(r.Box, n)
				continue
			}
			r.Box[n] = boxUse{Memory: next}
			if worked[n]++; worked[n] >= w.work {
				delete(jobs, n)
				delete(r.Box, n)
				delete(r.Others, n)
				o.done++
			}
		}
		sum = 0
		for _, u := range r.Box {
			sum += u.Memory
		}
		o.peak = max(o.peak, sum/mib)
		var list []*Job
		for i := range ws {
			if j := jobs[name(i)]; j != nil {
				list = append(list, j)
			}
		}
		if o.done+o.killed == len(ws) {
			break
		}
		p := decide(list, r, now)
		for n, c := range p.Caps {
			if j := jobs[n]; j != nil {
				j.Cap = c
			}
		}
		for _, j := range p.Start {
			j.State, j.Started = stateRunning, now
			r.Box[j.Name] = use(50)
		}
		if p.Pause != nil {
			p.Pause.Paused, p.Pause.PausedAt = true, now
		}
		if p.Resume != nil {
			p.Resume.Paused = false
		}
		now = now.Add(3 * time.Second)
	}
	return o
}

// Three hundred random mixes: every job ends. The figures are those of the
// rules as they were before they joined this line, and may not get worse: two
// mixes, of jobs that all grow long past what they were expected to need, use
// more than the machine has.
func TestRandomMixesAllEnd(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var total outcome
	jobs, over := 0, 0
	for n := range 300 {
		var ws []mixed
		for i := range 2 + rng.Intn(4) {
			ws = append(ws, mixed{int64(100 + rng.Intn(1800)), int64(5 + rng.Intn(80)), int64(128 + rng.Intn(900)),
				int64(50 + rng.Intn(600)), int64(rng.Intn(2) * rng.Intn(20)), i == 1 && rng.Intn(3) == 0, rng.Intn(60)})
		}
		o := mix(ws)
		if o.done+o.killed != len(ws) {
			t.Errorf("mix %d never ends: %+v of %d", n, o, len(ws))
		}
		if o.peak > 4096 {
			over++
		}
		total.done, total.killed, total.paused = total.done+o.done, total.killed+o.killed, total.paused+o.paused
		total.peak, jobs = max(total.peak, o.peak), jobs+len(ws)
	}
	if over > 2 || total.killed > 27 || total.paused > 41194 || total.peak > 5549 {
		t.Errorf("worse than the rules it came from: %d over, %+v of %d jobs", over, total, jobs)
	}
}

func TestRunArgs(t *testing.T) {
	got := runArgs(Job{Name: "p-1", Project: "p", Image: "i", Command: []string{"sh", "-c", "a b"}, Cap: 5}, "/f", "1")
	for _, want := range []string{"tentacles.job=p", "tentacles.queue=1", "1024", "/f:/app", "a b", "--memory-swap"} {
		if !slices.Contains(got, want) {
			t.Error(want, got)
		}
	}
	for _, never := range []string{"--privileged", "/var/run/docker.sock:/var/run/docker.sock"} {
		if slices.Contains(got, never) {
			t.Error(never, got)
		}
	}
}

func TestParseSizes(t *testing.T) {
	for in, want := range map[string]int64{"244.5MiB": 256376832, "1.5GB (virtual 2GB)": 0, "12kB": 12000, "0B": 0, "x": 0} {
		if got := parseSize(in); got != want {
			t.Errorf("%s: %d", in, got)
		}
	}
}

func TestSmallMachine(t *testing.T) {
	if got := usable(4096*mib, 8192*mib); got != 3840*mib {
		t.Error(got / mib)
	}
	if got := usable(16000*mib, 8192*mib); got != 6144*mib {
		t.Error(got / mib)
	}
}

func TestLearnsWhatAContainerJobTakes(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	j := Job{Project: "p", Image: "i", Command: []string{"a"}, PeakMemory: 1000 * mib, Disk: 1e9, Result: "succeeded"}
	s.learn(j)
	if m, d := s.expect(j, 1); m != 1200*mib || d != 12e8 {
		t.Error(m/mib, d)
	}
	other := Job{Project: "p", Image: "i", Command: []string{"b"}}
	if m, _ := s.expect(other, 1); m != 1200*mib {
		t.Error("a new command starts from its project and image")
	}
	other.Image = "j"
	if m, _ := s.expect(other, 1); m != 1 {
		t.Error("another image is another thing")
	}
	plain := Job{Project: "p", Command: []string{"a"}}
	if m, _ := s.expect(plain, 1); m != 1 {
		t.Error("a plain job learned from a container one")
	}
	// Cut or broken, it may have been far from its peak.
	cut := j
	cut.PeakMemory, cut.Result = 20*mib, "interrupted"
	s.learn(cut)
	if m, _ := s.expect(j, 1); m != 1200*mib {
		t.Error(m / mib)
	}
	j.Result, j.OOM, j.Cap = "failed (exit code 137)", true, 2000*mib
	s.learn(j)
	if m, _ := s.expect(j, 1); m != 3600*mib {
		t.Error("it ran out of memory and learned nothing", m/mib)
	}
}
