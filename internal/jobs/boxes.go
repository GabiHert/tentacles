package jobs

// Container jobs: where their command comes from, their supervisor, and what
// the dispatcher does for them. They share the store, the line and the
// dispatcher with plain jobs.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// supplier is an installed extension that runs containers.
type supplier struct {
	Name, Title, Bin string
}

var titleLine = regexp.MustCompile(`(?m)^# title: *(.+)$`)

func (s Store) extensionsDir() string { return filepath.Join(s.Dir, "extensions") }

// label is this store's value of queueLabel.
func (s Store) label() string {
	dir, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		dir = filepath.Clean(s.Dir)
	}
	sum := sha256.Sum256([]byte(dir))
	return fmt.Sprintf("%x", sum[:6])
}

func (s Store) docker(bin string) *docker { return &docker{bin: bin, mine: s.label()} }

// shell runs one function of an installed extension, as installing did. When
// its time is up, everything it started goes with it.
func (s Store) shell(ctx context.Context, name, script string) ([]byte, error) {
	c := exec.CommandContext(ctx, "/bin/sh", "-c",
		`PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"; . "./$0.sh"; `+script, name)
	c.Dir, c.WaitDelay = s.extensionsDir(), 5*time.Second
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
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
		if fi, err := os.Stat(bin); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 {
			continue
		}
		return supplier{Name: name, Title: title(name, string(text)), Bin: bin}, true
	}
	return supplier{}, false
}

var sharedApps struct {
	sync.Mutex
	of map[string]string // by store
}

// shared is the folder of the services that a job may start and others then
// use: the app the container command is in. It is looked up once.
func (s Store) shared() string {
	sharedApps.Lock()
	defer sharedApps.Unlock()
	app, known := sharedApps.of[s.Dir]
	if known {
		return app
	}
	if sup, ok := s.supplier(); ok {
		if real, err := filepath.EvalSymlinks(sup.Bin); err == nil {
			if i := strings.Index(real, ".app/"); i >= 0 {
				app = real[:i+len(".app/")]
			}
		}
	} else {
		// A Mac whose extension has no containers() yet. This goes away once
		// every Mac has been extended again.
		app = "/Applications/OrbStack.app/"
	}
	if sharedApps.of == nil {
		sharedApps.of = map[string]string{}
	}
	sharedApps.of[s.Dir] = app
	return app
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

// checkLimit is how long a check may take.
var checkLimit = 2 * time.Minute

// mayCheck says whether the software may be started now, and counts it as
// tried: at most once in checkEvery, for the dispatcher and reserve together.
func (s Store) mayCheck() bool {
	unlock, err := s.lock()
	if err != nil {
		return false
	}
	defer unlock()
	path := filepath.Join(s.Dir, "engine-checked")
	if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) < checkEvery {
		return false
	}
	return os.WriteFile(path, nil, 0o600) == nil
}

// startEngine runs the extension's check, which starts its software.
func (s Store) startEngine(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), checkLimit)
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
func (s Store) ReserveImage(project, image string, memory int64, known []string) (Job, error) {
	if image == "" || strings.HasPrefix(image, "-") || strings.ContainsAny(image, " \t\r\n") {
		return Job{}, errors.New("invalid image name")
	}
	sup, ok := s.supplier()
	if !ok {
		return Job{}, s.noContainers(known)
	}
	d := s.docker(sup.Bin)
	all, err := d.containers()
	if err != nil && s.machine().MayRun() && s.mayCheck() { // it may only be off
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
	// What containers cannot hold is refused before anything is copied.
	if memory > 0 {
		if err := checkMemory(memory, s.boxRoom(Job{Engine: sup.Bin})); err != nil {
			return Job{}, err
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
	memory, _, err := s.docker(j.Engine).machine()
	if err != nil {
		return jobsMemory(total, 0)
	}
	return usable(memory, total)
}

const pullingWhy = "downloading the image"

// runContainer is the supervisor of a container job, from the point where the
// guard allowed it. Its output is the job's.
func (s Store) runContainer(j Job) error {
	d := s.docker(j.Engine)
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
			x.State, x.Started, x.Why, x.Making = stateRunning, time.Now(), "", true
		}
		j = *x
		return nil
	})
	if err != nil || j.State != stateRunning {
		return err
	}
	err = d.start(j, s.Path(j))
	if cerr := s.change(j.Name, func(x *Job) error { x.Making = false; return nil }); cerr != nil {
		log.Printf("jobs: %v", cerr)
	}
	if err != nil {
		// The name may be another's: only a container of ours is followed.
		e, ierr := d.inspect(j.Name)
		if ierr != nil || !e.Ours || e.State == "created" {
			if !s.machine().MayRun() {
				return s.containerEnded(d, j, nil, false) // cut as it started
			}
			if ierr == nil && e.Ours {
				_ = d.remove(j.Name) // made and never ran: of no use
			}
			return s.didNotStart(j.Name, err)
		}
	}
	if s.cancelled(j.Name) { // asked while there was nothing to kill yet
		cancelContainer(s, j)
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
	partial := false // the output on file may lack some
	for {
		if err := d.logs(context.Background(), j.Name, true, since, os.Stdout); err != nil || !since.IsZero() {
			partial = true
		}
		since = time.Now()
		e, err := d.inspect(j.Name)
		switch {
		case err == nil && !e.Ours: // gone, and the name is another's
			return s.containerEnded(d, j, nil, partial)
		case err == nil && (e.State == "exited" || e.State == "dead"):
			return s.containerEnded(d, j, &e, partial)
		case err == nil: // still there: the output is followed again
			silent = time.Time{}
		case !s.machine().MayRun(): // the guard stopped everything
			return s.containerEnded(d, j, nil, partial)
		case silent.IsZero():
			silent = since
		case since.Sub(silent) > engineWait:
			return s.containerEnded(d, j, nil, partial)
		}
		time.Sleep(time.Second)
	}
}

// containerEnded records how a job ended; e is nil when nobody could tell. A
// job that succeeded loses its container, once its output is saved and its end
// is written down. partial says that the output has to be saved again.
func (s Store) containerEnded(d *docker, j Job, e *ending, partial bool) error {
	if e != nil && partial && s.saveLogs(d, j.Name) == nil {
		partial = false
	}
	succeeded := e != nil && e.Exit == 0
	err := s.change(j.Name, func(x *Job) error {
		x.State, x.Paused, x.Why, x.Ended, x.Making = stateEnded, false, "", time.Now(), false
		x.Result, x.Partial = "interrupted", partial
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
		s.learn(*x)
		return nil
	})
	// With output still to be saved, the container is the dispatcher's.
	if err != nil || !succeeded || partial || j.Keep || s.cancelled(j.Name) || d.removed(j.Name) != nil {
		return err
	}
	return s.change(j.Name, func(x *Job) error { x.Tidied = true; return nil })
}

// cancelContainer kills the container of a job being cancelled, if it is ours.
// A paused one may not take the signal.
func cancelContainer(s Store, j Job) {
	d := s.docker(j.Engine)
	e, err := d.state(j.Name)
	if err != nil || !e.Ours { // not there yet: its supervisor kills it when it is
		return
	}
	if e.State == "paused" {
		_ = d.resume(j.Name)
	}
	_ = d.kill(j.Name)
}

// checkEvery is the least time between two tries to start the software.
var checkEvery = 2 * time.Minute

var (
	// patience is how long a tick waits for the software before going on
	// without it.
	patience = 3 * time.Second
	// silence is how long the software may take to answer before it counts as
	// down.
	silence = 30 * time.Second
	// lateWait is how long a container that was being made is waited for.
	lateWait = time.Minute
	// tidyEvery is how often finished containers are looked over.
	tidyEvery = time.Minute
)

// answered is what became of a question to the software.
type answered int

const (
	heard  answered = iota
	asking          // the question is still under way
	down            // an error, or a long silence
)

// engineState is what the dispatcher keeps of the software between ticks. What
// may hang is done beside the loop.
type engineState struct {
	d      docker            // used by the question under way, one at a time
	answer chan engineAnswer // of the question under way
	asked  time.Time

	mu             sync.Mutex
	checking       bool
	tidying        bool
	tidied         time.Time
	wanted, atRest bool
}

type engineAnswer struct {
	memory int64
	cpus   int
	all    []container
	used   map[string]boxUse
	images map[string]bool
	err    error
}

// ask gets what the software says. A late answer is taken by the tick that
// finds it.
func (g *engineState) ask(bin, mine string, images []string) (engineAnswer, answered) {
	wait := time.Duration(0)
	if g.answer == nil {
		g.d.bin, g.d.mine = bin, mine
		g.answer, g.asked, wait = make(chan engineAnswer, 1), time.Now(), patience
		go func(to chan<- engineAnswer, d *docker) {
			var a engineAnswer
			if a.memory, a.cpus, a.err = d.machine(); a.err == nil {
				a.all, a.err = d.containers()
			}
			if a.err == nil {
				a.used, a.err = d.used()
			}
			if a.err == nil {
				a.images = map[string]bool{}
				for _, image := range images {
					a.images[image] = d.hasImage(image)
				}
			}
			to <- a
		}(g.answer, &g.d)
	}
	late := time.NewTimer(wait)
	defer late.Stop()
	select {
	case a := <-g.answer:
		g.answer = nil
		switch {
		case a.err != nil:
			return a, down
		case time.Since(g.asked) > silence: // too old to act on: asked again
			return a, asking
		}
		return a, heard
	case <-late.C:
		if time.Since(g.asked) > silence {
			return engineAnswer{}, down
		}
		return engineAnswer{}, asking
	}
}

// wake runs the extension's check beside the loop, which goes on with the plain
// jobs.
func (s Store) wake(extension string) {
	g := s.engine
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checking {
		return
	}
	g.checking = true
	go func() {
		// The guard is asked right before anything is started.
		if s.machine().MayRun() && s.mayCheck() {
			if err := s.startEngine(extension); err != nil {
				log.Printf("jobs: %s: %v", extension, err)
			}
		}
		g.mu.Lock()
		g.checking = false
		g.mu.Unlock()
	}()
}

// look fills in the room for containers and brings the jobs up to date with
// them. jobs are the live ones. The command is nil without container jobs.
func (s Store) look(jobs []*Job, r *room) *docker {
	var first, waiting *Job
	var images []string
	for _, j := range jobs {
		if j.Image == "" {
			continue
		}
		first = j
		if j.State == stateWaiting {
			images = append(images, j.Image)
			if waiting == nil {
				waiting = j
			}
		}
	}
	if first == nil {
		return nil
	}
	d := s.docker(first.Engine)
	a, got := s.engine.ask(d.bin, d.mine, images)
	switch got {
	case asking:
		r.BoxAsking = true
		return d
	case down:
		r.BoxDown = "waiting for " + s.titleOf(first.Extension) + " to answer"
		if waiting != nil {
			s.wake(waiting.Extension)
		}
		return d
	}
	r.BoxMemory, r.BoxCPUs = usable(a.memory, s.machine().Memory()), a.cpus
	if s.shared() != "" { // or what the machine already takes is unknown
		r.BoxTotal = a.memory
	}
	r.Box, r.Others, r.Images = a.used, map[string]bool{}, a.images
	by := map[string]container{}
	for _, c := range a.all {
		if c.Ours {
			by[c.Name] = c
		} else if c.up() {
			r.Others[c.Name] = true
		}
	}
	for _, j := range jobs {
		c, there := by[j.Name]
		if j.Image == "" || j.State != stateRunning || !there || !c.up() {
			continue
		}
		u := a.used[j.Name]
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
			cancelContainer(s, *j)
		}
	}
	return d
}

// keepFailed is how long a failed job's container stays for a look inside.
const keepFailed = 24 * time.Hour

func (j Job) failed() bool { return j.Result != "succeeded" }

// untidy says whether a finished container job may still have its container.
func (j Job) untidy() bool { return j.Image != "" && j.State == stateEnded && !j.Tidied }

// saveLogs writes a container's whole output over the job's, or nothing.
func (s Store) saveLogs(d *docker, name string) error {
	f, err := os.CreateTemp(s.jobDir(name), "output-*") // made 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when the rename worked
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := errors.Join(d.logs(ctx, name, false, time.Time{}, f), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.outputPath(name))
}

// discard removes a container whose job is over, its output saved first when
// the file may lack some.
func (s Store) discard(d *docker, j Job, c container) error {
	if c.up() { // a job that is over runs nothing
		s.end(d, c)
	}
	if j.Partial || j.Result == "interrupted" || j.Result == "" {
		if err := s.saveLogs(d, j.Name); err != nil && d.exists(j.Name) {
			return fmt.Errorf("%s: %w", j.Name, err)
		}
	}
	return d.removed(j.Name)
}

// end kills a container, which a paused one may not take.
func (s Store) end(d *docker, c container) {
	if c.State == "paused" {
		_ = d.resume(c.Name)
	}
	_ = d.kill(c.Name)
}

// orphaned says whether a container of ours has no job at all. One whose job
// cannot be read is not: what cannot be read is kept.
func (s Store) orphaned(name string) bool {
	if !validName.MatchString(name) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.jobDir(name), "job.json"))
	return errors.Is(err, fs.ErrNotExist)
}

// tidyBeside looks over finished containers beside the loop, now and then, and
// at once when disk has become wanted or there is nothing left to do.
func (s Store) tidyBeside(all []Job, wanted, rest, late bool) {
	i := slices.IndexFunc(all, func(j Job) bool { return j.Image != "" })
	if i < 0 {
		return
	}
	g := s.engine
	g.mu.Lock()
	defer g.mu.Unlock()
	due := late || time.Since(g.tidied) >= tidyEvery || wanted && !g.wanted || rest && !g.atRest
	if g.tidying || !due {
		return
	}
	g.tidying, g.tidied, g.wanted, g.atRest = true, time.Now(), wanted, rest
	d, jobs := s.docker(all[i].Engine), slices.Clone(all)
	go func() {
		if err := s.tidy(d, jobs, wanted); err != nil {
			log.Printf("jobs: %v", err)
		}
		g.mu.Lock()
		g.tidying = false
		g.mu.Unlock()
	}()
}

// busy says whether finished containers are still being looked over.
func (g *engineState) busy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.tidying
}

// tidy gives back the space of finished containers. A failed job's container
// stays a while, unless disk is wanted. A container of ours with no live job
// is killed, however it came to be. Nothing is started for this.
func (s Store) tidy(d *docker, jobs []Job, wanted bool) (err error) {
	all, lerr := d.containers()
	if lerr != nil {
		return nil // another time
	}
	there := map[string]bool{}
	for _, c := range all {
		if !c.Ours {
			continue
		}
		there[c.Name] = true
		j, jerr := s.load(c.Name)
		if jerr != nil {
			if s.orphaned(c.Name) {
				s.end(d, c)
				err = errors.Join(err, d.removed(c.Name))
			}
			continue
		}
		if j.State != stateEnded {
			continue
		}
		if c.up() {
			s.end(d, c)
		}
		if j.Making { // it has come: nothing more to wait for
			err = errors.Join(err, s.change(j.Name, func(x *Job) error { x.Making = false; return nil }))
		}
		over := j.Ended
		if over.IsZero() {
			over = j.Lost
		}
		if j.Keep || j.failed() && !wanted && time.Since(over) < keepFailed {
			continue
		}
		c.State = "exited"
		if derr := s.discard(d, j, c); derr != nil {
			err = errors.Join(err, derr)
			continue
		}
		delete(there, c.Name)
	}
	for _, j := range jobs {
		if !j.untidy() || there[j.Name] {
			continue
		}
		cerr := s.change(j.Name, func(x *Job) error { x.Tidied = x.State == stateEnded; return nil })
		if !errors.Is(cerr, fs.ErrNotExist) {
			err = errors.Join(err, cerr)
		}
	}
	return err
}

// dropContainers removes, for "clean", the containers of finished jobs and
// those of no job. It takes the store's lock only to decide: removing may take
// minutes. gone are the finished jobs whose containers are out of the way. It
// says how many containers of older versions there are: they are left alone.
func (s Store) dropContainers() (gone map[string]bool, err error) {
	gone = map[string]bool{}
	sup, found := s.supplier()
	var d *docker
	var list []container
	lerr := errors.New("no installed extension runs containers")
	if found {
		d = s.docker(sup.Bin)
		list, lerr = d.containers()
	}

	unlock, err := s.lock()
	if err != nil {
		return gone, err
	}
	all, err := s.List()
	by := map[string]container{}
	var orphans []container
	older, unseen := 0, 0
	for _, c := range list {
		switch {
		case !c.Ours:
			older++
		case s.orphaned(c.Name):
			orphans = append(orphans, c)
		default:
			by[c.Name] = c
		}
	}
	var finished []Job // with a container to remove
	for _, j := range all {
		if j.Image == "" || j.State != stateEnded {
			continue
		}
		switch _, there := by[j.Name]; {
		case there:
			finished = append(finished, j)
		case lerr != nil && !j.Tidied:
			unseen++
		default:
			gone[j.Name] = true
		}
	}
	unlock()

	for _, c := range orphans {
		s.end(d, c)
		err = errors.Join(err, d.removed(c.Name))
	}
	for _, j := range finished {
		if derr := s.discard(d, j, by[j.Name]); derr != nil {
			err = errors.Join(err, derr)
		} else {
			gone[j.Name] = true
		}
	}
	if unseen > 0 {
		err = fmt.Errorf("the containers of %d job(s) could not be removed, so they stay: %w", unseen, lerr)
	}
	if older > 0 && s.Err != nil {
		fmt.Fprintf(s.Err, "%d container(s) of an older version were left alone\n", older)
	}
	return gone, err
}
