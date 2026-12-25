package jobs

// The two processes that outlive the command: each job's supervisor, and the
// dispatcher.

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// detach starts command in a session of its own, so that it outlives the SSH
// connection.
func detach(command []string, last string, out *os.File, extra ...*os.File) error {
	if len(command) == 0 {
		return errors.New("nothing to run it with")
	}
	args := slices.Clone(command[1:])
	if last != "" {
		args = append(args, last)
	}
	c := exec.Command(command[0], args...)
	c.Dir = "/" // never one of the jobs' folders
	c.Stdout, c.Stderr = out, out
	c.ExtraFiles = extra
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	// Reaped whenever it ends, by a dispatcher that outlives many of them. A
	// command that exits first leaves it to the system.
	go c.Wait()
	return nil
}

// Run runs a job to its end. It is the job's supervisor.
func (s Store) Run(name string) error {
	syscall.CloseOnExec(3) // the lock is this process's, not the job's
	var j Job
	// The guard spares this process, so it asks for itself, right before the
	// command: the lid may have opened since the dispatcher asked. Asked before
	// the lock is taken, which a slow guard must not hold up.
	may := s.machine().MayRun()
	err := s.change(name, func(x *Job) error {
		switch {
		case x.State != stateStarting: // no longer this supervisor's to run
			return nil
		case s.cancelled(name):
			x.State, x.Result, x.Started, x.Ended = stateEnded, "cancelled", time.Time{}, time.Now()
		case !may: // the job goes back to its place in line
			x.State, x.Started, x.Why = stateWaiting, time.Time{}, stoppedWhy
		case x.Image != "": // still starting: its image may have to come first
			j = *x
		default:
			// Said before the command starts: from here on it is never run again.
			x.State = stateRunning
		}
		j = *x
		return nil
	})
	if err == nil && j.State == stateStarting && j.Image != "" {
		return s.runContainer(j)
	}
	if err != nil || j.State != stateRunning {
		return err
	}
	// A login shell sets PATH the way the user's own Terminal does.
	c := exec.Command("/bin/zsh", append([]string{"-lc", `exec "$@"`, "job"}, j.Command...)...)
	c.Dir = s.Path(j)
	c.Env = append(os.Environ(), jobVariable+"="+name)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = c.Start(); err == nil {
		pid := c.Process.Pid
		if err := s.change(name, func(x *Job) error { x.PID, x.PIDStart = pid, startOf(pid); return nil }); err != nil {
			fmt.Fprintln(os.Stderr, "tentacles:", err)
		}
		if s.cancelled(name) { // asked while there was nothing to signal yet
			s.signal(name, syscall.SIGTERM)
		}
		err = c.Wait()
		// Whatever the job left behind would run without anyone counting it.
		s.kill(name)
	}
	return s.change(name, func(x *Job) error {
		x.State, x.Paused, x.Why, x.Tree = stateEnded, false, "", nil
		x.Ended, x.Result = time.Now(), result(err)
		if s.cancelled(name) {
			x.Result = "cancelled"
		}
		s.learn(*x)
		return nil
	})
}

func result(err error) string {
	var exit *exec.ExitError
	if err == nil {
		return "succeeded"
	}
	if !errors.As(err, &exit) {
		return "failed: " + err.Error()
	}
	if ws := exit.Sys().(syscall.WaitStatus); ws.Signaled() {
		return "killed"
	}
	return fmt.Sprintf("failed (exit code %d)", exit.ExitCode())
}

// tickEvery is how often the dispatcher looks. Tests of the whole program look
// more often.
var tickEvery = 3 * time.Second

func (s Store) dispatcherPath() string { return filepath.Join(s.Dir, "dispatcher") }

// kick starts a dispatcher unless one is at work. If it is killed alone, the
// shell above it brings it back; the guard kills that shell only when no
// dispatcher runs under it.
func (s Store) kick() error {
	if len(s.Dispatch) == 0 || held(s.dispatcherPath()) {
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	// Its complaints, kept short.
	path := filepath.Join(s.Dir, "dispatcher.log")
	mode := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(path); err == nil && fi.Size() > 1<<20 {
		mode |= os.O_TRUNC
	}
	out, err := os.OpenFile(path, mode, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	loop := []string{"/bin/sh", "-c", `while [ -x "$0" ]; do "$0" "$@" && exit; sleep 3; done`}
	return detach(append(loop, s.Dispatch...), "", out)
}

// Revive starts the dispatcher again when jobs need one, as after a restart of
// the Mac.
func (s Store) Revive() error {
	// What the files say: one whose supervisor and dispatcher both died is
	// not over until a dispatcher has seen to what it left running.
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "jobs"))
	for _, e := range entries {
		if j, err := s.load(e.Name()); err == nil && j.State != "" && j.State != stateEnded {
			return s.kick()
		}
	}
	// And the one slot of the version before.
	name, err := s.anyLive()
	if err != nil || name == "" {
		return err
	}
	return s.kick()
}

// RunDispatcher looks after the jobs until none runs or waits. Only one does at
// a time.
func (s Store) RunDispatcher() error {
	s.frozen, s.seen, s.engine = map[string]time.Time{}, map[string]bool{}, &engineState{}
	for {
		if err := os.MkdirAll(s.Dir, 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(s.dispatcherPath(), os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return err
		}
		// The kernel gives the lock back if this process dies, however it dies.
		// Someone probing holds it for an instant, so it is tried a few times.
		for tries := 0; syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil; tries++ {
			if tries == 20 {
				return f.Close() // another one is at work
			}
			time.Sleep(10 * time.Millisecond)
		}
		if f.Truncate(0) == nil {
			fmt.Fprintln(f, os.Getpid())
		}
		for {
			more, err := s.tick()
			if err != nil {
				log.Printf("jobs: %v", err)
			}
			if !more && err == nil {
				break
			}
			time.Sleep(tickEvery)
		}
		f.Close()
		// A job queued just before the release found this one still running.
		if more, err := s.pending(); err != nil || !more {
			return err
		}
	}
}

// pending says whether a job still needs the dispatcher. One still being
// uploaded does not: queueing it starts one.
func (s Store) pending() (bool, error) {
	all, err := s.List()
	return slices.ContainsFunc(all, func(j Job) bool { return j.live() && j.State != stateCopying }), err
}

// reconcile brings the files up to date with the supervisors, whatever
// happened while no dispatcher was looking.
func (s Store) reconcile() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(s.Dir, "jobs"))
	for _, e := range entries {
		alive := held(s.alivePath(e.Name()))
		j, lerr := s.load(e.Name())
		if lerr != nil {
			continue
		}
		switch {
		case j.State == stateCopying && s.abandoned(j):
			err = errors.Join(err, s.drop(j))
		case (j.State == stateWaiting || j.State == stateStarting && !alive) && s.cancelled(j.Name):
			j.State, j.Result, j.Why, j.Ended = stateEnded, "cancelled", "", time.Now()
			err = errors.Join(err, s.save(j))
		case j.State == stateStarting && !alive: // its command never began
			j.State, j.Started, j.Tries = stateWaiting, time.Time{}, j.Tries+1
			if j.Tries > 3 {
				j.State, j.Result, j.Ended = stateEnded, "failed: it could not be started", time.Now()
			}
			err = errors.Join(err, s.save(j))
		case j.State == stateRunning && !alive: // its supervisor died
			// Killed before it is called ended: nothing runs uncounted.
			// A container is not among this Mac's processes: the tidying that
			// follows kills one that was left running.
			if j.Image == "" {
				s.kill(j.Name)
			} else {
				j.Lost = time.Now()
			}
			j.State, j.Paused, j.Why, j.Ended = stateEnded, false, "", time.Time{}
			if s.cancelled(j.Name) {
				j.Result = "cancelled"
			}
			err = errors.Join(err, s.save(j))
		}
	}
	unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

const stoppedWhy = "the Mac is stopped, or its guard does not answer"

// tick looks at everything once. more is false when nothing is left to do.
func (s Store) tick() (more bool, err error) {
	if err := s.reconcile(); err != nil {
		log.Printf("jobs: %v", err) // the others go on
	}
	all, err := s.List()
	if err != nil {
		return true, err
	}
	if s.engine == nil {
		s.engine = &engineState{}
	}
	var jobs []*Job
	for _, j := range all {
		if j.live() && j.State != stateCopying {
			if at, ok := s.frozen[j.Name]; ok {
				j.Paused, j.PausedAt = true, at
			}
			jobs = append(jobs, &j)
		}
	}
	// With nothing left to do, containers are looked over once more, and a job
	// that arrives meanwhile is seen at the next tick.
	// One whose container was being made when its supervisor died is waited
	// for: it may yet appear.
	late := slices.ContainsFunc(all, func(j Job) bool {
		return j.Image != "" && j.Making && j.State == stateEnded && time.Since(j.Lost) < lateWait
	})
	if len(jobs) == 0 {
		s.tidyBeside(all, false, true, late)
		return s.engine.busy() || late, nil
	}
	s.engine.mu.Lock()
	s.engine.atRest = false
	s.engine.mu.Unlock()
	m := s.machine()
	// With the lid open nothing starts or resumes.
	if !m.MayRun() {
		for _, j := range jobs {
			if j.State == stateWaiting && j.Why != stoppedWhy {
				err = errors.Join(err, s.wait(j.Name, stoppedWhy))
			}
		}
		return true, err
	}
	processes, err := m.Processes()
	if err != nil {
		return true, err
	}
	free, err := s.diskFree(m)
	if err != nil {
		return true, err
	}
	r := room{DiskFree: free, CPUs: m.CPUs(), Pressed: m.Pressed(), Used: map[string]int64{}}
	counted := map[int]bool{}
	for _, j := range jobs {
		if j.Image != "" || j.State != stateRunning && j.State != stateStarting {
			continue
		}
		var tree []Member
		stray := false
		for pid, p := range members(*j, s.resolved(*j), s.shared(), processes) {
			counted[pid] = true
			r.Used[j.Name] += p.Footprint
			tree = append(tree, Member{pid, p.Start})
			stray = stray || p.Stopped
		}
		// Stopped and not paused when first seen: a dispatcher died between
		// the two, or could not write. It goes on, if it may. Later the job
		// may stop processes of its own.
		if stray && !s.seen[j.Name] && !j.Paused && j.State == stateRunning && m.MayRun() {
			s.signal(j.Name, syscall.SIGCONT)
		}
		if s.seen != nil {
			s.seen[j.Name] = true
		}
		if !j.legacy {
			err = errors.Join(err, s.note(j.Name, tree, r.Used[j.Name]))
		}
	}
	// What the containers' software takes itself, if its app is known.
	app := s.shared()
	var outside int64
	for _, p := range processes {
		if !counted[p.PID] {
			outside += p.Footprint
			if app != "" && strings.HasPrefix(p.Path, app) {
				r.Engine += p.Footprint
			}
		}
	}
	r.Memory = jobsMemory(m.Memory(), outside)
	engine := s.look(jobs, &r)
	p := decide(jobs, r, time.Now())
	err = errors.Join(err, s.apply(p, jobs, free, engine))
	s.tidyBeside(all, p.Reclaim, false, late)
	return true, err
}

// diskFree is the smaller room of the two places jobs write to: the projects
// may be a link to another volume.
func (s Store) diskFree(m Machine) (int64, error) {
	free, err := m.DiskFree(s.Dir)
	if err != nil {
		return 0, err
	}
	if projects, err := m.DiskFree(filepath.Join(s.Dir, "projects")); err == nil {
		free = min(free, projects)
	}
	return free, nil
}

// note remembers the processes of a job and the most it took.
func (s Store) note(name string, tree []Member, used int64) error {
	slices.SortFunc(tree, func(a, b Member) int { return cmp.Compare(a.PID, b.PID) })
	return s.change(name, func(x *Job) error {
		if x.State == stateRunning {
			x.Tree, x.PeakMemory = tree, max(x.PeakMemory, used)
		}
		return nil
	})
}

// wait records why a job waits, and sets its files aside.
func (s Store) wait(name, why string) error {
	return s.change(name, func(x *Job) error {
		if x.State != stateWaiting {
			return nil
		}
		x.Why = why
		return s.ownFolder(x)
	})
}

const (
	noMemoryWhy = "there was not enough memory for all; it goes on by itself"
	nearWhy     = "it came near its memory limit; it goes on by itself when another job ends"
	noDiskWhy   = "the jobs' disk is almost full; it goes on by itself when there is room"
)

func (s Store) apply(p plan, jobs []*Job, free int64, engine *docker) (err error) {
	// Smaller limits first, so that the sum never goes over.
	limited := slices.DeleteFunc(slices.Clone(jobs), func(j *Job) bool {
		_, ok := p.Caps[j.Name]
		return !ok || j.State != stateRunning
	})
	slices.SortStableFunc(limited, func(a, b *Job) int {
		return cmp.Compare(p.Caps[a.Name]-a.Cap, p.Caps[b.Name]-b.Cap)
	})
	for _, j := range limited {
		limit := p.Caps[j.Name]
		if e := engine.limit(j.Name, limit); e != nil {
			err = errors.Join(err, e)
			continue
		}
		err = errors.Join(err, s.change(j.Name, func(x *Job) error { x.Cap = limit; return nil }))
	}
	pause := p.Pause
	if pause != nil && s.cancelled(pause.Name) {
		pause = nil
	}
	if pause != nil && pause.Image != "" {
		if e := engine.pause(pause.Name); e != nil {
			err, pause = errors.Join(err, e), nil
		}
	}
	if j := pause; j != nil {
		why := noMemoryWhy
		if p.Near {
			why = nearWhy
		} else if free < diskShort {
			why = noDiskWhy
		}
		// Stopped first: a disk that takes no writes is when this matters most.
		if j.Image == "" {
			s.stop(j.Name)
		}
		j.Paused = true
		werr := s.change(j.Name, func(x *Job) error {
			if x.State == stateRunning {
				x.Paused, x.Why, x.PausedAt = true, why, time.Now()
			}
			return nil
		})
		if werr != nil && s.frozen != nil {
			s.frozen[j.Name] = time.Now()
		}
		err = errors.Join(err, werr)
	}
	for _, j := range jobs {
		// What started since. Never one being cancelled: it must hear that.
		if j.Image == "" && j.Paused && j != p.Resume && !s.cancelled(j.Name) {
			s.stop(j.Name)
		}
	}
	if j := p.Resume; j != nil {
		var processes map[int]Process
		if j.Image == "" {
			processes = s.tree(j.Name)
		}
		// The guard is asked right before anything starts or goes on.
		may := s.machine().MayRun()
		if may && j.Image != "" {
			if e := engine.resume(j.Name); e != nil {
				err, may = errors.Join(err, e), false
			}
		}
		if may {
			for pid := range processes {
				_ = syscall.Kill(pid, syscall.SIGCONT)
			}
			delete(s.frozen, j.Name)
			err = errors.Join(err, s.change(j.Name, func(x *Job) error { x.Paused, x.Why = false, ""; return nil }))
		}
	}
	for _, j := range p.Start {
		if !s.machine().MayRun() {
			break
		}
		err = errors.Join(err, s.begin(j.Name, p.Caps[j.Name]))
	}
	for _, j := range jobs {
		if j.State == stateWaiting && j.Why != "" {
			err = errors.Join(err, s.wait(j.Name, j.Why))
		}
	}
	return err
}

// begin starts a waiting job; limit is a container's memory limit.
func (s Store) begin(name string, limit int64) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	j, err := s.load(name)
	if err != nil || j.State != stateWaiting || s.cancelled(name) {
		return err
	}
	j.Cap = limit
	return s.spawn(&j)
}
