package jobs

// Which processes are a job's. macOS keeps no such list, so it is pieced
// together: the job's own process and what descends from it, its session and
// group, those carrying the job's name in their environment, orphans working
// in its folder, and those already seen.
//
// What this does not reach: a process that started a session of its own, lost
// its parent before it was ever seen, runs a program of macOS itself (which
// hides its environment) and works outside the job's folder; and whatever a
// job asks another program to run, such as a container or a simulator.

import (
	"os"
	"strings"
	"syscall"
	"time"
)

// Process is one process of this user.
type Process struct {
	PID, PPID, PGID, SID int
	Start                int64 // microseconds since 1970
	Footprint            int64 // the memory it is charged for
	Path, Cwd            string
	Job                  string // the job its environment names
	Stopped              bool
}

// Member is a process once seen as a job's.
type Member struct {
	PID   int   `json:"pid"`
	Start int64 `json:"start"`
}

// jobVariable names the job in the environment of its processes.
const jobVariable = "TENTACLES_JOB"

func under(path, folder string) bool {
	return folder != "" && (path == folder || strings.HasPrefix(path, folder+"/"))
}

// members picks the job's processes out of all, by pid. folder is the job's,
// with its links resolved. shared is the folder of services that a job may
// start and others then use, or empty.
func members(j Job, folder, shared string, all []Process) map[int]Process {
	isShared := func(path string) bool { return shared != "" && strings.HasPrefix(path, shared) }
	seen := map[Member]bool{}
	for _, m := range j.Tree {
		seen[m] = true
	}
	// The pid of a process that is gone may be another's by now.
	root := j.PID > 0
	for _, p := range all {
		if p.PID == j.PID && j.PIDStart != 0 && p.Start != j.PIDStart {
			root = false
		}
	}
	// When the job's supervisor died before it could write the pid, the job's
	// start stands for the start of its process.
	since := j.PIDStart
	if since == 0 && !j.Started.IsZero() {
		since = j.Started.UnixMicro()
	}
	found := map[int]Process{}
	self := os.Getpid()
	for _, p := range all {
		if p.PID == self || p.PID <= 1 {
			continue
		}
		inGroup := root && p.PGID == j.PID && p.Start >= j.PIDStart
		mine := root && (p.PID == j.PID || p.SID == j.PID && p.Start >= j.PIDStart) || inGroup ||
			seen[Member{p.PID, p.Start}] || j.State != "" && p.Job == j.Name ||
			p.PPID == 1 && since != 0 && p.Start >= since && under(p.Cwd, folder)
		if mine && (inGroup || !isShared(p.Path)) {
			found[p.PID] = p
		}
	}
	for grown := true; grown; {
		grown = false
		for _, p := range all {
			if _, ok := found[p.PID]; ok || p.PID == self {
				continue
			}
			if _, ok := found[p.PPID]; ok && !isShared(p.Path) {
				found[p.PID], grown = p, true
			}
		}
	}
	return found
}

// tree is the job's processes now.
func (s Store) tree(name string) map[int]Process {
	j, err := s.load(name)
	if err != nil {
		return nil
	}
	all, err := s.machine().Processes()
	if err != nil {
		return nil
	}
	return members(j, s.resolved(j), s.shared(), all)
}

// signal sends sig to every process of the job.
func (s Store) signal(name string, sig syscall.Signal) (reached int) {
	for pid := range s.tree(name) {
		if syscall.Kill(pid, sig) == nil {
			reached++
		}
	}
	return reached
}

// stop freezes every process of the job, and those they start meanwhile.
func (s Store) stop(name string) {
	stopped := map[int]bool{}
	for range 5 {
		more := false
		for pid := range s.tree(name) {
			if !stopped[pid] && syscall.Kill(pid, syscall.SIGSTOP) == nil {
				stopped[pid], more = true, true
			}
		}
		if !more {
			return
		}
	}
}

// kill ends the job's processes, since one can start others meanwhile.
func (s Store) kill(name string) {
	for range 10 {
		if s.signal(name, syscall.SIGKILL) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
