package jobs

// Container jobs: where their command comes from, their supervisor, and what
// the dispatcher does for them. They share the store, the line and the
// dispatcher with plain jobs.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// supplier is an installed extension that runs containers.
type supplier struct {
	Name, Title, Bin string
}

var titleLine = regexp.MustCompile(`(?m)^# title: *(.+)$`)

func (s Store) extensionsDir() string { return filepath.Join(s.Dir, "extensions") }

// shell runs one function of an installed extension, as installing did.
func (s Store) shell(ctx context.Context, name, script string) ([]byte, error) {
	c := exec.CommandContext(ctx, "/bin/sh", "-c",
		`PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"; . "./$0.sh"; `+script, name)
	c.Dir, c.WaitDelay = s.extensionsDir(), 5*time.Second
	return c.Output()
}

// supplier asks the installed extensions for their container command. Asking
// starts nothing.
func (s Store) supplier() (supplier, bool) {
	files, _ := filepath.Glob(filepath.Join(s.extensionsDir(), "*.sh"))
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".sh")
		text, err := os.ReadFile(f)
		if err != nil || !validName.MatchString(name) || !strings.Contains(string(text), "containers()") {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), quick)
		out, err := s.shell(ctx, name, "containers")
		cancel()
		bin := strings.TrimSpace(string(out))
		if err != nil || !filepath.IsAbs(bin) || strings.ContainsAny(bin, "\n\r") {
			continue
		}
		return supplier{Name: name, Title: title(name, string(text)), Bin: bin}, true
	}
	return supplier{}, false
}

func title(name, script string) string {
	if m := titleLine.FindStringSubmatch(script); m != nil {
		return strings.TrimSpace(m[1])
	}
	return name
}

func (s Store) titleOf(name string) string {
	text, _ := os.ReadFile(filepath.Join(s.extensionsDir(), name+".sh"))
	return title(name, string(text))
}

// startEngine runs the extension's check, which starts its software.
func (s Store) startEngine(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err := s.shell(ctx, name, "check >/dev/null 2>&1")
	return err
}

// noContainers says why this Mac runs no containers. known are the extensions
// there are that could.
func (s Store) noContainers(known []string) error {
	for _, name := range known {
		if _, err := os.Stat(filepath.Join(s.extensionsDir(), name+".sh")); err == nil {
			return fmt.Errorf("the extension %s there is from before containers: run tentacles extend %s again", name, name)
		}
	}
	if len(known) == 0 {
		return errors.New("no installed extension runs containers")
	}
	return fmt.Errorf("no installed extension runs containers; tentacles extend %s adds one", strings.Join(known, " or "))
}

// usable is the memory containers may share: what their machine has, less a
// little for itself, and never what macOS and the guard need.
func usable(machine, mac int64) int64 {
	m := machine - max(256<<20, machine/16)
	return max(minMemory, min(m, mac-max(2<<30, mac/5)))
}

// ReserveImage is Reserve for a container job. It fails before anything is
// copied when no installed extension runs containers; known are the ones that
// could, for the message.
func (s Store) ReserveImage(project, image string, known []string) (Job, error) {
	if image == "" || strings.HasPrefix(image, "-") || strings.ContainsAny(image, " \t\r\n") {
		return Job{}, errors.New("invalid image name")
	}
	sup, ok := s.supplier()
	if !ok {
		return Job{}, s.noContainers(known)
	}
	d := &docker{bin: sup.Bin}
	all, err := d.containers()
	if err != nil && s.machine().MayRun() { // it may only be off
		if serr := s.startEngine(sup.Name); serr == nil {
			all, err = d.containers()
		}
	}
	// Still down: the job waits in line for it.
	names, busy := map[string]bool{}, map[string]bool{}
	for _, c := range all {
		names[c.Name] = true
		if !c.Ours && c.up() {
			busy["projects/"+c.Project] = true
		}
	}
	return s.reserve(project, names, busy, func(j *Job) {
		j.Image, j.Engine, j.Extension = image, sup.Bin, sup.Name
	})
}

// boxRoom is the memory a container job may be given. Software that is down
// leaves the Mac's own figure.
func (s Store) boxRoom(j Job) int64 {
	total := s.machine().Memory()
	memory, _, err := (&docker{bin: j.Engine}).machine()
	if err != nil {
		return jobsMemory(total, 0)
	}
	return usable(memory, total)
}

const pullingWhy = "downloading the image"

// runContainer is the supervisor of a container job, from the point where the
// guard allowed it. Its output is the job's.
func (s Store) runContainer(j Job) error {
	d := &docker{bin: j.Engine}
	if !d.hasImage(j.Image) {
		if err := s.change(j.Name, func(x *Job) error { x.Why = pullingWhy; return nil }); err != nil {
			return err
		}
		ctx, done := s.untilCancelled(j.Name)
		err := d.pull(ctx, j.Image)
		done()
		// A download the guard cut failed for no fault of the job, which goes
		// back to its place below.
		if err != nil && !s.cancelled(j.Name) && s.machine().MayRun() {
			return s.didNotStart(j.Name, err)
		}
	}
	// A download can take long: the guard is asked again.
	may := s.machine().MayRun()
	err := s.change(j.Name, func(x *Job) error {
		switch {
		case x.State != stateStarting:
		case s.cancelled(x.Name):
			x.State, x.Result, x.Started, x.Ended, x.Why, x.Tidied = stateEnded, "cancelled", time.Time{}, time.Now(), "", true
		case !may:
			x.State, x.Started, x.Why = stateWaiting, time.Time{}, stoppedWhy
		default:
			// Said before it starts: from here on it is never run again.
			x.State, x.Started, x.Why = stateRunning, time.Now(), ""
		}
		j = *x
		return nil
	})
	if err != nil || j.State != stateRunning {
		return err
	}
	if err := d.start(j, s.Path(j)); err != nil {
		e, ierr := d.inspect(j.Name)
		if ierr != nil || e.State == "created" {
			if !s.machine().MayRun() {
				return s.containerEnded(d, j, nil) // cut as it started
			}
			_ = d.remove(j.Name) // one that was made and never ran is of no use
			return s.didNotStart(j.Name, err)
		}
	}
	if s.cancelled(j.Name) { // asked while there was nothing to kill yet
		_ = d.kill(j.Name)
	}
	return s.watch(d, j)
}

// untilCancelled is a context that ends when the job is cancelled.
func (s Store) untilCancelled(name string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() {
		for ctx.Err() == nil {
			if s.cancelled(name) {
				cancel()
			}
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
		}
	})
	return ctx, func() { cancel(); wg.Wait() }
}

// didNotStart ends a job whose container never ran, saying why in its output.
func (s Store) didNotStart(name string, cause error) error {
	fmt.Println("tentacles:", cause)
	first, _, _ := strings.Cut(cause.Error(), "\n")
	return s.change(name, func(x *Job) error {
		x.State, x.Why, x.Started, x.Ended, x.Tidied = stateEnded, "", time.Time{}, time.Now(), true
		x.Result = "failed: " + first
		if s.cancelled(name) {
			x.Result = "cancelled"
		}
		return nil
	})
}

// engineWait is how long a supervisor waits for software that stopped
// answering under its job. Tests wait less.
var engineWait = 2 * time.Minute

// watch follows a container to its end and records it.
func (s Store) watch(d *docker, j Job) error {
	var since, silent time.Time
	for {
		_ = d.logs(context.Background(), j.Name, true, since, os.Stdout)
		since = time.Now()
		e, err := d.inspect(j.Name)
		switch {
		case err == nil && (e.State == "exited" || e.State == "dead"):
			return s.containerEnded(d, j, &e)
		case err == nil: // still there: the output is followed again
			silent = time.Time{}
		case !s.machine().MayRun(): // the guard stopped everything
			return s.containerEnded(d, j, nil)
		case silent.IsZero():
			silent = since
		case since.Sub(silent) > engineWait:
			return s.containerEnded(d, j, nil)
		}
		time.Sleep(time.Second)
	}
}

// containerEnded records how a job ended; e is nil when nobody could tell. A
// job that succeeded loses its container at once, its output being saved.
func (s Store) containerEnded(d *docker, j Job, e *ending) error {
	succeeded := e != nil && e.Exit == 0
	gone := succeeded && !j.Keep && !s.cancelled(j.Name) && d.removed(j.Name) == nil
	return s.change(j.Name, func(x *Job) error {
		x.State, x.Paused, x.Why, x.Ended = stateEnded, false, "", time.Now()
		x.Result = "interrupted"
		if e != nil {
			x.OOM, x.Disk = e.OOM, max(x.Disk, e.Disk)
			switch {
			case succeeded:
				x.Result = "succeeded"
			default:
				x.Result = fmt.Sprintf("failed (exit code %d)", e.Exit)
			}
		}
		if s.cancelled(x.Name) {
			x.Result = "cancelled"
		}
		x.Tidied = gone
		s.learn(*x)
		return nil
	})
}

// cancelContainer kills the container of a job being cancelled. A paused one
// may not take the signal.
func cancelContainer(j Job) {
	d := &docker{bin: j.Engine}
	if j.Paused {
		_ = d.resume(j.Name)
	}
	_ = d.kill(j.Name) // not there yet: its supervisor kills it when it is
}

// checkEvery is the least time between two tries to start the software.
var checkEvery = 2 * time.Minute

// engineState is what the dispatcher keeps of the software between ticks.
type engineState struct {
	d        docker
	mu       sync.Mutex
	checking bool
	checked  time.Time
}

// wake runs the extension's check beside the loop, which goes on with the plain
// jobs.
func (s Store) wake(extension string) {
	g := s.engine
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checking || time.Since(g.checked) < checkEvery {
		return
	}
	g.checking, g.checked = true, time.Now()
	go func() {
		if err := s.startEngine(extension); err != nil {
			log.Printf("jobs: %s: %v", extension, err)
		}
		g.mu.Lock()
		g.checking = false
		g.mu.Unlock()
	}()
}

// look fills in the room for containers and brings the jobs up to date with
// them. jobs are the live ones. ok is false when the software does not answer.
func (s Store) look(jobs []*Job, r *room) (d *docker, ok bool) {
	var first, waiting *Job
	for _, j := range jobs {
		if j.Image != "" {
			first = j
			if j.State == stateWaiting && waiting == nil {
				waiting = j
			}
		}
	}
	if first == nil {
		return nil, false
	}
	d = &s.engine.d
	d.bin = first.Engine
	down := func() (*docker, bool) {
		r.BoxDown = "waiting for " + s.titleOf(first.Extension) + " to answer"
		if waiting != nil {
			s.wake(waiting.Extension)
		}
		return d, false
	}
	memory, cpus, err := d.machine()
	if err != nil {
		return down()
	}
	all, err := d.containers()
	if err != nil {
		return down()
	}
	used, err := d.used()
	if err != nil {
		return down()
	}
	r.BoxMemory, r.BoxCPUs = usable(memory, s.machine().Memory()), cpus
	r.Box, r.Others, r.Images = used, map[string]bool{}, map[string]bool{}
	by := map[string]container{}
	for _, c := range all {
		if c.Ours {
			by[c.Name] = c
		} else if c.up() {
			r.Others[c.Name] = true
		}
	}
	for _, j := range jobs {
		if j.Image == "" {
			continue
		}
		if _, seen := r.Images[j.Image]; !seen && j.State == stateWaiting {
			r.Images[j.Image] = d.hasImage(j.Image)
		}
		c, there := by[j.Name]
		if j.State != stateRunning || !there || !c.up() {
			continue
		}
		u := used[j.Name]
		err := s.change(j.Name, func(x *Job) error {
			if x.State != stateRunning {
				return nil
			}
			x.PeakMemory, x.Disk = max(x.PeakMemory, u.Memory), max(x.Disk, u.Disk)
			// What docker says wins: a dispatcher may have died between the two.
			if paused := c.State == "paused"; paused != x.Paused {
				x.Paused, x.Why = paused, ""
				if paused {
					x.PausedAt, x.Why = time.Now(), noMemoryWhy
				}
			}
			*j = *x
			return nil
		})
		if err != nil {
			log.Printf("jobs: %v", err)
		}
		if s.cancelled(j.Name) {
			cancelContainer(*j)
		}
	}
	return d, true
}

// keepFailed is how long a failed job's container stays for a look inside.
const keepFailed = 24 * time.Hour

func (j Job) failed() bool { return j.Result != "succeeded" }

// untidy says whether a finished container job may still have its container.
func (j Job) untidy() bool { return j.Image != "" && j.State == stateEnded && !j.Tidied }

// saveLogs writes a container's whole output over the job's, or nothing. It is
// for a job whose supervisor did not see its end.
func (s Store) saveLogs(d *docker, name string) error {
	tmp := s.outputPath(name) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	err = errors.Join(d.logs(ctx, name, false, time.Time{}, f), f.Close())
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, s.outputPath(name))
}

// discard removes the container of a finished job, its output saved first.
func (s Store) discard(d *docker, j Job, c container, there bool) error {
	if !there {
		return nil
	}
	if c.up() { // a job that is over runs nothing
		if c.State == "paused" {
			_ = d.resume(j.Name)
		}
		_ = d.kill(j.Name)
	}
	if j.Result == "interrupted" || j.Result == "" {
		if err := s.saveLogs(d, j.Name); err != nil && d.exists(j.Name) {
			return fmt.Errorf("%s: %w", j.Name, err)
		}
	}
	return d.removed(j.Name)
}

// tidy gives back the space of finished containers. A failed job's container
// stays a while, unless disk is wanted. Nothing is started for this.
func (s Store) tidy(d *docker, jobs []Job, wanted bool) (err error) {
	var by map[string]container
	for _, j := range jobs {
		if !j.untidy() {
			continue
		}
		if by == nil {
			if d == nil {
				d = &docker{bin: j.Engine}
			}
			all, lerr := d.containers()
			if lerr != nil {
				return nil // another time
			}
			by = map[string]container{}
			for _, c := range all {
				if c.Ours {
					by[c.Name] = c
				}
			}
		}
		c, there := by[j.Name]
		over := j.Ended
		if over.IsZero() {
			over = j.Lost
		}
		keep := j.Keep || j.failed() && !wanted && time.Since(over) < keepFailed
		if there && keep && !c.up() {
			continue
		}
		if there && keep { // still running, though the job is over
			_ = d.kill(j.Name)
			continue
		}
		if derr := s.discard(d, j, c, there); derr != nil {
			err = errors.Join(err, derr)
			continue
		}
		cerr := s.change(j.Name, func(x *Job) error { x.Tidied = true; return nil })
		if !errors.Is(cerr, fs.ErrNotExist) {
			err = errors.Join(err, cerr)
		}
	}
	return err
}

// dropContainers removes the containers of finished jobs, for "clean". stuck
// are those that could not be, whose files stay too. It says how many
// containers of older versions there are: they are left alone.
func (s Store) dropContainers(all []Job) (stuck map[string]bool, older int, err error) {
	stuck = map[string]bool{}
	sup, found := s.supplier()
	var d *docker
	var list []container
	lerr := errors.New("no installed extension runs containers")
	if found {
		d = &docker{bin: sup.Bin}
		list, lerr = d.containers()
	}
	by := map[string]container{}
	for _, c := range list {
		if c.Ours {
			by[c.Name] = c
		} else {
			older++
		}
	}
	for _, j := range all {
		if !j.untidy() {
			continue
		}
		if lerr != nil {
			stuck[j.Name] = true
			continue
		}
		c, there := by[j.Name]
		if derr := s.discard(d, j, c, there); derr != nil {
			stuck[j.Name], err = true, errors.Join(err, derr)
		}
	}
	if lerr != nil && len(stuck) > 0 {
		err = fmt.Errorf("the containers of %d job(s) could not be removed, so they stay: %w", len(stuck), lerr)
	}
	return stuck, older, err
}
