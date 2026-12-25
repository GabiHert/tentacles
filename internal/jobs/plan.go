package jobs

// What the dispatcher does next, from what is known. No side effects.

import (
	"cmp"
	"fmt"
	"math"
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
	// headroom is what each running container may always still grow by.
	headroom = 128 << 20
	// nearLimit is the percentage of its limit where a container is paused:
	// at the limit it would be killed.
	nearLimit = 90
)

// room is the Mac as the dispatcher found it. Plain jobs and containers each
// have their own memory: containers live in their software's machine.
type room struct {
	Memory   int64 // that jobs may share
	DiskFree int64
	CPUs     int
	Pressed  bool             // macOS itself is critically short of memory
	Used     map[string]int64 // what each plain job takes now

	BoxMemory int64             // that containers may share
	BoxCPUs   int               // 0 when unknown
	Box       map[string]boxUse // every running container, also other people's
	// Others are the running jobs of older versions. They end some day; any
	// other container, such as a database, is taken as there to stay.
	Others map[string]bool
	Images map[string]bool // the images that are there already
	// BoxTotal is all the memory of the containers' machine, and Engine what
	// that machine takes of the Mac now. A total of 0 is not known.
	BoxTotal, Engine int64
	// BoxDown says why no container can start now.
	BoxDown string
	// BoxAsking is that a question to its software is still under way.
	BoxAsking bool
}

type plan struct {
	Start         []*Job
	Pause, Resume *Job
	Near          bool             // Pause came near its own limit
	Reclaim       bool             // disk is wanted: finished containers may go
	Caps          map[string]int64 // new memory limits of containers
}

// jobsMemory is what jobs may share: the Mac's memory, less a reserve for
// macOS and its owner, less what runs outside any job.
func jobsMemory(total, outside int64) int64 {
	return max(minMemory, total-max(2<<30, total/5)-outside)
}

// firstMemory is what a job that never ran is expected to need.
func firstMemory(room int64) int64 { return min(max(room/5, minMemory), maxFirst) }

// kind is the jobs of one memory room, as they are now.
type kind struct {
	memory, held, used int64
	awake, running     int // awake are those not paused
}

func (k kind) full() bool { return k.used > k.memory/100*97 }

// decide sets Why on the jobs that wait and changes nothing else in them.
func decide(jobs []*Job, r room, now time.Time) (p plan) {
	p.Caps = map[string]int64{}
	var active, queue []*Job
	ours := map[string]*Job{}
	for _, j := range jobs {
		switch j.State {
		case stateStarting, stateRunning:
			active = append(active, j)
			if j.Image != "" {
				ours[j.Name] = j
			}
		case stateWaiting:
			queue = append(queue, j)
		}
	}
	plain, box := kind{memory: r.Memory}, kind{memory: r.BoxMemory}

	// Containers that are not ours. One that stays takes its memory out of the
	// room; an older version's job holds its share until it ends.
	for name, u := range r.Box {
		if ours[name] == nil && !r.Others[name] {
			box.memory -= max(128<<20, u.Memory+u.Memory/4)
		}
	}
	box.memory = max(box.memory, minMemory)
	// What each container holds: what it is expected to need, or takes already.
	holds := map[string]int64{}
	var othersHold, diskToCome, diskOfOurs, unused int64
	for name, u := range r.Box {
		j := ours[name]
		if j == nil && !r.Others[name] {
			continue
		}
		box.used += u.Memory
		if j == nil { // never touched, always counted
			holds[name] = max(firstMemory(box.memory), u.Memory+u.Memory/4)
			box.held += holds[name]
			othersHold += holds[name]
			box.awake++
			box.running++
		}
	}
	for _, j := range active {
		if j.Image == "" {
			u := r.Used[j.Name]
			need := max(j.NeedMemory, u+u/10)
			if j.legacy { // nobody said what it needs
				need = max(firstMemory(r.Memory), u+u/4)
			}
			plain.held, plain.used = plain.held+need, plain.used+u
			plain.running++
			if !j.Paused {
				plain.awake++
			}
			continue
		}
		u := r.Box[j.Name]
		holds[j.Name] = max(j.NeedMemory, u.Memory+u.Memory/10)
		box.held += holds[j.Name]
		box.running++
		if !j.Paused {
			box.awake++
		}
		// The Mac already counts what a container uses, as use outside jobs.
		unused += max(0, holds[j.Name]-u.Memory)
		diskToCome += max(0, j.NeedDisk-u.Disk)
		diskOfOurs += u.Disk
	}
	paused := slices.ContainsFunc(active, func(j *Job) bool { return j.Paused })

	slices.SortStableFunc(queue, func(a, b *Job) int {
		return cmp.Or(a.Queued.Compare(b.Queued), cmp.Compare(a.Name, b.Name))
	})
	running := plain.running + box.running
	// The containers' machine can only still grow to its total: no promise is
	// charged to the Mac beyond that.
	grow := int64(math.MaxInt64)
	if r.BoxTotal > 0 {
		grow = max(0, r.BoxTotal-r.Engine)
	}
	unused = min(unused, grow)
	free, boxFree := r.Memory-plain.held-unused, box.memory-box.held
	disk := r.DiskFree - diskFloor - diskToCome
	p.Reclaim = r.DiskFree < diskFloor
	holding := ""
	for _, j := range queue {
		isBox := j.Image != ""
		need := min(j.NeedMemory, r.Memory)
		var needDisk int64
		macNeed := need // what it may still take from the Mac
		if isBox {
			need = min(j.NeedMemory, box.memory)
			if needDisk = j.NeedDisk; !r.Images[j.Image] {
				needDisk += firstImage
			}
			macNeed = min(need, max(0, grow-unused))
		}
		switch {
		case isBox && r.BoxAsking:
			// Nothing new to say until its software answers, but the room held
			// for one that has waited stays held.
			if holding == "" && r.DiskFree >= diskFloor && now.Sub(j.Queued) >= holdAfter {
				holding = j.Name
			}
			continue
		case holding != "":
			j.Why = "room is held for " + holding + ", which has waited longer"
		case isBox && r.BoxDown != "":
			j.Why = r.BoxDown
			continue // and nothing is held for it: it could not start
		case r.Pressed && running > 0:
			j.Why = "the Mac is short of memory"
		case paused:
			j.Why = "a job is paused for lack of room"
		case running >= r.CPUs || isBox && r.BoxCPUs > 0 && box.running >= r.BoxCPUs:
			j.Why = fmt.Sprintf("%d jobs already run, one per core", running)
		// Alone, it may try: what it needs is only an estimate.
		case macNeed > free && running > 0:
			j.Why = fmt.Sprintf("needs %s of memory, %s are free", gigabytes(need), gigabytes(max(0, free)))
		case isBox && need > boxFree && box.running > 0:
			j.Why = fmt.Sprintf("needs %s of memory for containers, %s are free", gigabytes(need), gigabytes(max(0, boxFree)))
		case isBox && needDisk > disk && (running > 0 || r.DiskFree < diskFloor):
			p.Reclaim = true
			j.Why = fmt.Sprintf("needs %s of disk, %s are free", gigabytes(needDisk), gigabytes(max(0, disk)))
		case r.DiskFree < diskFloor:
			j.Why = "less than 1 GB of disk is free"
		default:
			j.Why = ""
			p.Start = append(p.Start, j)
			running, free = running+1, free-macNeed
			if isBox {
				unused += macNeed
				p.Reclaim = p.Reclaim || needDisk > disk
				holds[j.Name] = need
				box.held, box.running = box.held+need, box.running+1
				boxFree, disk = boxFree-need, disk-needDisk
			}
			continue
		}
		// Holding only helps if it could fit once our own jobs are over.
		fits := r.DiskFree >= diskFloor
		if isBox {
			// It has to fit the Mac's room too, or holding gains nothing.
			// Only an older version's container makes that a thing to ask: alone,
			// a job may try.
			fits = (len(r.Others) == 0 || min(need, grow) <= r.Memory) && (len(r.Others) == 0 && r.DiskFree+diskOfOurs > diskFloor ||
				need <= box.memory-othersHold && needDisk <= r.DiskFree+diskOfOurs-diskFloor)
		}
		if holding == "" && fits && now.Sub(j.Queued) >= holdAfter {
			holding = j.Name
		}
	}

	// Oldest first. One that is starting has no time yet: it is the newest.
	slices.SortStableFunc(active, func(a, b *Job) int {
		if as, bs := a.State == stateStarting, b.State == stateStarting; as != bs {
			if as {
				return 1
			}
			return -1
		}
		return a.Started.Compare(b.Started)
	})
	// While the containers' software says nothing, their use is unknown: none
	// is limited, paused or resumed on it.
	silent := r.BoxDown != "" || r.BoxAsking
	if !silent {
		p.limits(active, holds, ours, r, box, plain.memory)
	}

	short := r.DiskFree < diskShort
	awake := plain.awake + box.awake
	oldestBox := slices.IndexFunc(active, func(j *Job) bool { return j.Image != "" })
	// A container about to reach its limit would be killed there. It is paused
	// instead, until others end and its limit rises. The oldest goes on.
	for i, j := range slices.Backward(active) {
		if silent || j.Image == "" || i == oldestBox || j.State != stateRunning || j.Paused || box.awake < 2 {
			continue
		}
		if use := r.Box[j.Name].Memory; use > j.Asked && use > p.limit(j)/100*nearLimit {
			p.Pause, p.Near = j, true
			return p
		}
	}
	// A paused job keeps its memory. So after one, the figures alone pause no
	// other: only a while later, with macOS still critically short or the jobs
	// above all the room there is.
	var last time.Time
	for _, j := range active {
		if j.Paused && j.PausedAt.After(last) {
			last = j.PausedAt
		}
	}
	recent := paused && now.Sub(last) < nextPause
	enough := func(k kind) bool { return paused && (recent || !r.Pressed && k.used <= k.memory) }
	of := func(j *Job) kind {
		if j.Image != "" {
			return box
		}
		return plain
	}
	for _, j := range slices.Backward(active) {
		if j.Paused || j.legacy || j.Cancelling || silent && j.Image != "" {
			continue
		}
		// An image on its way is not there to be waited for.
		if _, there := r.Box[j.Name]; j.Image != "" && (j.State == stateStarting || j.Making) && !there {
			continue
		}
		// What the newest is paused for: a disk or a Mac that is short, or its
		// own room being full. The last one awake goes on.
		k := of(j)
		shared := short || r.Pressed && !enough(k)
		if !(shared && awake > 1 || k.full() && !enough(k) && k.awake > 1) {
			continue
		}
		// One still starting cannot be paused yet, and the older ones are not
		// to pay for it.
		if j.State == stateRunning {
			p.Pause = j
			return p
		}
		break
	}

	for _, j := range active { // the oldest first
		if !j.Paused || silent && j.Image != "" {
			continue
		}
		k := of(j)
		roomy := !r.Pressed && !k.full() && k.used < k.memory/100*85 && r.DiskFree > diskFloor
		margin := r.DiskFree >= diskFloor // under it nothing goes on for disk
		patient := !r.Pressed && !k.full() && margin && now.Sub(j.PausedAt) > longPause
		if j.Image != "" {
			use, limit := r.Box[j.Name].Memory, p.limit(j)
			roomy = roomy && use < limit/100*75
			patient = patient && use <= limit/100*nearLimit
		}
		if roomy || patient || awake == 0 || k.awake == 0 && margin && !r.Pressed {
			p.Resume = j
			break
		}
	}
	return p
}

// limit is what a container may take once the plan is done.
func (p plan) limit(j *Job) int64 {
	if l, ok := p.Caps[j.Name]; ok {
		return l
	}
	return j.Cap
}

// limits gives each container all that the others do not use, less some room
// for them to grow. active are the oldest first.
func (p *plan) limits(active []*Job, holds map[string]int64, ours map[string]*Job, r room, box kind, mac int64) {
	spare := max(0, box.memory-box.held)
	starting := map[string]*Job{}
	for _, j := range p.Start {
		starting[j.Name] = j
	}
	var oldest *Job
	if i := slices.IndexFunc(active, func(j *Job) bool { return j.Image != "" }); i >= 0 {
		oldest = active[i]
	}
	for name, h := range holds {
		j := ours[name]
		if j == nil {
			j = starting[name]
		}
		// One whose use is missing from the answer is left as it is.
		if j == nil || j.State == stateStarting || j.State == stateRunning && r.Box[name].Memory == 0 {
			continue
		}
		// It does not depend on its own use, or it would grow along with it.
		u := r.Box[name].Memory
		limit := box.memory
		for other, holds := range holds {
			if other == name {
				continue
			}
			if o := ours[other]; o != nil && o.Paused {
				holds = r.Box[other].Memory
			} else if o != nil {
				now := r.Box[other].Memory
				holds = min(holds, now+now/10+headroom)
			}
			limit -= holds
		}
		limit = max(limit, min(h, j.NeedMemory)+spare)
		// The oldest may also use what others hold and do not take: if they
		// come to need it, they are paused, and it finishes.
		if j == oldest {
			limit = max(limit, box.memory-(box.used-u))
		}
		limit = min(limit, box.memory)
		// Never lowered below what it uses: the kernel would kill it.
		if j.Cap > 0 {
			limit = max(limit, min(j.Cap, u+u/10))
		}
		limit = limit >> 20 << 20
		if d := limit - j.Cap; j.Cap == 0 || d > j.Cap/20 || -d > j.Cap/20 {
			p.Caps[name] = limit
		}
	}
}

func gigabytes(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/1e9) }
