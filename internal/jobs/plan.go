package jobs

// What the dispatcher does next, from what is known. No side effects.

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

const (
	// holdAfter is how long a job may see later ones go ahead of it. Then
	// room is held until it fits.
	holdAfter = 10 * time.Minute
	// nextPause is how long a pause is given before macOS saying that it is
	// still critically short pauses another. A paused job keeps its memory, so
	// the figures alone would pause them all.
	nextPause = 30 * time.Second
	// longPause is when a paused job goes on even with little to spare.
	longPause = 5 * time.Minute
	// diskFloor is always left free where the jobs are.
	diskFloor = 1_000_000_000
	// diskShort is when the newest job is paused, to spare the others.
	diskShort = 600_000_000
	minMemory = 512 << 20
	maxFirst  = 2048 << 20
)

// room is the Mac as the dispatcher found it.
type room struct {
	Memory   int64 // that jobs may share
	DiskFree int64
	CPUs     int
	Pressed  bool             // macOS itself is critically short of memory
	Used     map[string]int64 // what each job takes now
}

type plan struct {
	Start         []*Job
	Pause, Resume *Job
}

// jobsMemory is what jobs may share: the Mac's memory, less a reserve for
// macOS and its owner, less what runs outside any job.
func jobsMemory(total, outside int64) int64 {
	return max(minMemory, total-max(2<<30, total/5)-outside)
}

// firstMemory is what a job that never ran is expected to need.
func firstMemory(room int64) int64 { return min(max(room/5, minMemory), maxFirst) }

// decide sets Why on the jobs that wait and changes nothing else in them.
func decide(jobs []*Job, r room, now time.Time) (p plan) {
	var active, queue []*Job
	for _, j := range jobs {
		switch j.State {
		case stateStarting, stateRunning:
			active = append(active, j)
		case stateWaiting:
			queue = append(queue, j)
		}
	}
	var held, used int64
	awake := 0
	for _, j := range active {
		u := r.Used[j.Name]
		need := max(j.NeedMemory, u+u/10)
		if j.legacy { // nobody said what it needs
			need = max(firstMemory(r.Memory), u+u/4)
		}
		held, used = held+need, used+u
		if !j.Paused {
			awake++
		}
	}
	paused := slices.ContainsFunc(active, func(j *Job) bool { return j.Paused })

	slices.SortStableFunc(queue, func(a, b *Job) int {
		return cmp.Or(a.Queued.Compare(b.Queued), cmp.Compare(a.Name, b.Name))
	})
	running, free, holding := len(active), r.Memory-held, ""
	for _, j := range queue {
		need := min(j.NeedMemory, r.Memory)
		switch {
		case holding != "":
			j.Why = "room is held for " + holding + ", which has waited longer"
		case r.Pressed && running > 0:
			j.Why = "the Mac is short of memory"
		case paused:
			j.Why = "a job is paused for lack of room"
		case running >= r.CPUs:
			j.Why = fmt.Sprintf("%d jobs already run, one per core", running)
		// Alone, it may try: what it needs is only an estimate.
		case need > free && running > 0:
			j.Why = fmt.Sprintf("needs %s of memory, %s are free", gigabytes(need), gigabytes(max(0, free)))
		case r.DiskFree < diskFloor:
			j.Why = "less than 1 GB of disk is free"
		default:
			j.Why = ""
			p.Start = append(p.Start, j)
			running, free = running+1, free-need
			continue
		}
		// Holding only helps if it could fit once our own jobs are over.
		if holding == "" && r.DiskFree >= diskFloor && now.Sub(j.Queued) >= holdAfter {
			holding = j.Name
		}
	}

	// Oldest first. One that is starting has no time yet: it is the newest.
	slices.SortStableFunc(active, func(a, b *Job) int {
		if a.Started.IsZero() != b.Started.IsZero() {
			return -cmp.Compare(a.Started.Unix(), b.Started.Unix())
		}
		return a.Started.Compare(b.Started)
	})
	full := r.Pressed || used > r.Memory/100*97
	short := r.DiskFree < diskShort
	// A paused job keeps its memory. So after one, the figures alone pause no
	// other: only a while later, with macOS still critically short or the jobs
	// above all the room there is.
	enough := false
	if paused {
		var last time.Time
		for _, j := range active {
			if j.Paused && j.PausedAt.After(last) {
				last = j.PausedAt
			}
		}
		enough = now.Sub(last) < nextPause || !r.Pressed && used <= r.Memory
	}
	// The last one awake goes on: pausing it would help nobody.
	if (full && !enough || short) && awake > 1 {
		for _, j := range slices.Backward(active) {
			_, there := r.Used[j.Name]
			// One still starting with no process yet has nothing to stop.
			if j.Paused || j.legacy || j.Cancelling || j.State == stateStarting && !there {
				continue
			}
			// With a process it cannot be paused yet, and the older ones are
			// not to pay for it.
			if j.State == stateRunning {
				p.Pause = j
				return p
			}
			break
		}
	}
	roomy := !full && used < r.Memory/100*85 && r.DiskFree > diskFloor
	for _, j := range active { // the oldest first
		patient := !full && !short && now.Sub(j.PausedAt) > longPause
		if j.Paused && (roomy || patient || awake == 0) {
			p.Resume = j
			break
		}
	}
	return p
}

func gigabytes(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/1e9) }
