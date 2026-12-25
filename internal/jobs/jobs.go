// Package jobs runs jobs on the borrowed Mac: as many as fit at once, the rest
// in line, and it remembers how each one ended.
//
// Every job has a supervisor of its own, which holds a lock while it lives, so
// that a job is known to run however its supervisor dies. One dispatcher
// starts, pauses and resumes them. The other commands only change job files,
// under a lock. The daemon depends on none of this.
package jobs

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

// What a job's file says it is doing. A file of the version before this one
// says nothing.
const (
	stateCopying  = "copying"
	stateWaiting  = "waiting"
	stateStarting = "starting" // its command has not begun
	stateRunning  = "running"
	stateEnded    = "ended"
)

type Job struct {
	Name    string    `json:"name"`
	Project string    `json:"project"`
	Command []string  `json:"command"`
	Started time.Time `json:"started,omitzero"`
	Ended   time.Time `json:"ended,omitzero"`
	PID     int       `json:"pid,omitempty"` // of the job's first process
	// Result is how it ended. From List it is also "waiting" or "running".
	Result  string    `json:"result,omitempty"`
	State   string    `json:"state,omitempty"`
	Created time.Time `json:"created,omitzero"`
	Queued  time.Time `json:"queued,omitzero"`
	// Folder is where it works, inside the store's folder.
	Folder     string    `json:"folder,omitempty"`
	Copy       bool      `json:"copy,omitempty"` // Folder is this job's own
	NeedMemory int64     `json:"need_memory,omitempty"`
	PeakMemory int64     `json:"peak_memory,omitempty"`
	Paused     bool      `json:"paused,omitempty"`
	PausedAt   time.Time `json:"paused_at,omitzero"`
	Why        string    `json:"why,omitempty"` // it waits or is paused
	PIDStart   int64     `json:"pid_start,omitempty"`
	Tree       []Member  `json:"tree,omitempty"`
	Tries      int       `json:"tries,omitempty"`
	// Image makes it a container job; Engine is the docker-compatible command
	// that runs it, which the extension Extension supplied.
	Image     string `json:"image,omitempty"`
	Engine    string `json:"engine,omitempty"`
	Extension string `json:"extension,omitempty"`
	Keep      bool   `json:"keep,omitempty"`  // its container stays until "clean"
	Asked     int64  `json:"asked,omitempty"` // the memory the person gave, if any
	Cap       int64  `json:"cap,omitempty"`   // the container's memory limit
	Disk      int64  `json:"disk,omitempty"`  // written outside /app
	NeedDisk  int64  `json:"need_disk,omitempty"`
	OOM       bool   `json:"oom,omitempty"`
	Tidied    bool   `json:"tidied,omitempty"` // its container is gone
	Making    bool   `json:"making,omitempty"` // its container is being made
	// Partial says the output on file may lack some of the container's.
	Partial bool `json:"partial,omitempty"`
	// Lost is when a job was found over with nobody having seen it end.
	Lost time.Time `json:"lost,omitzero"`
	// Cancelling is true while a running job is being asked to stop.
	Cancelling bool `json:"-"`
	legacy     bool // run by the version before this one
}

// live says whether the job is yet to end.
func (j Job) live() bool { return j.State != stateEnded && j.State != "" }

// Machine is the borrowed Mac, as the jobs see it.
type Machine interface {
	// MayRun is false while the guard has everything stopped, and also when
	// the guard does not answer.
	MayRun() bool
	Memory() int64
	CPUs() int
	Pressed() bool
	DiskFree(dir string) (int64, error)
	Processes() ([]Process, error)
}

// ThisMac is the real Machine, but for the guard, which Allowed asks.
type ThisMac struct{ Allowed func() bool }

func (m ThisMac) MayRun() bool { return m.Allowed != nil && m.Allowed() }

// Store keeps jobs and project copies under Dir.
type Store struct {
	Dir string
	// Supervise is the command that runs Run in a new process; the job's name
	// is added to it. Dispatch is the one that runs RunDispatcher.
	Supervise, Dispatch []string
	Machine             Machine
	Err                 io.Writer // notes for whoever follows an output
	// frozen are the pauses the dispatcher could not write down.
	frozen map[string]time.Time
	// seen are the jobs the dispatcher has looked at before.
	seen map[string]bool
	// looked is called by get between its two looks; only tests set it.
	looked func()
	// engine is what the dispatcher keeps of the container software.
	engine *engineState
}

func (s Store) machine() Machine {
	if s.Machine == nil {
		return ThisMac{}
	}
	return s.Machine
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// copies cannot be a project: names do not start with a dot.
const copies = "projects/.copies"

// staleCopy is when an upload nobody finished is given up.
const staleCopy = 24 * time.Hour

func (s Store) jobDir(name string) string     { return filepath.Join(s.Dir, "jobs", name) }
func (s Store) outputPath(name string) string { return filepath.Join(s.jobDir(name), "output.log") }
func (s Store) alivePath(name string) string  { return filepath.Join(s.jobDir(name), "alive") }

// Path is the folder a job works in.
func (s Store) Path(j Job) string { return filepath.Join(s.Dir, j.Folder) }

func (s Store) resolved(j Job) string {
	p, err := filepath.EvalSymlinks(s.Path(j))
	if err != nil {
		return ""
	}
	return p
}

// cancelPath exists once someone asked for the job to be cancelled.
func (s Store) cancelPath(name string) string { return filepath.Join(s.jobDir(name), "cancel") }

func (s Store) cancelled(name string) bool {
	_, err := os.Stat(s.cancelPath(name))
	return err == nil
}

// lock holds the job files. What is done under it is short.
func (s Store) lock() (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Join(s.Dir, "jobs"), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// held says whether a process holds the lock on a file. The kernel gives it
// back however that process dies.
func held(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// legacyRunning is the job in the one slot of the version before this one.
func (s Store) legacyRunning() string {
	path := filepath.Join(s.Dir, "running")
	if !held(path) {
		return ""
	}
	b, _ := os.ReadFile(path)
	return string(b)
}

type busyError string

func (e busyError) Error() string { return "a job is already running: " + string(e) }

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "write-*") // made 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when the rename worked
	_, err = f.Write(b)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s Store) save(j Job) error {
	return writeJSON(filepath.Join(s.jobDir(j.Name), "job.json"), j)
}

func (s Store) load(name string) (Job, error) {
	var j Job
	if !validName.MatchString(name) {
		return j, errors.New("invalid job name")
	}
	b, err := os.ReadFile(filepath.Join(s.jobDir(name), "job.json"))
	if errors.Is(err, os.ErrNotExist) {
		return j, fmt.Errorf("no such job: %s", name)
	}
	if err != nil {
		return j, err
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return j, err
	}
	// The name is used in paths: it is the folder's or nothing.
	if j.Name != name {
		return Job{}, fmt.Errorf("%s holds the file of another job", name)
	}
	return j, nil
}

// change edits one job under the lock.
func (s Store) change(name string, f func(*Job) error) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	j, err := s.load(name)
	if err != nil {
		return err
	}
	if err := f(&j); err != nil {
		return err
	}
	return s.save(j)
}

// get reads a job and says what it is really doing.
func (s Store) get(name string) (Job, error) {
	// Asked first: a supervisor writes how its job ended before it lets go.
	alive, legacy := held(s.alivePath(name)), s.legacyRunning()
	if s.looked != nil {
		s.looked()
	}
	j, err := s.load(name)
	// It may have started between the two looks: a file that says so with
	// nobody at the lock is read once more, both of them.
	if err == nil && !alive && (j.State == stateStarting || j.State == stateRunning) {
		alive = held(s.alivePath(name))
		j, err = s.load(name)
	}
	if err != nil {
		return j, err
	}
	s.settle(&j, alive, legacy)
	return j, nil
}

func (s Store) settle(j *Job, alive bool, legacy string) {
	// What to call an end nobody wrote down.
	gone := "interrupted"
	if s.cancelled(j.Name) {
		gone = "cancelled"
	}
	end := func() {
		j.State, j.Paused, j.Why = stateEnded, false, ""
		j.Result = cmp.Or(j.Result, gone)
	}
	if j.State == "" { // a file of the version before this one
		j.Created, j.Folder = j.Started, "projects/"+j.Project
		if j.Result == "" && j.Name == legacy {
			j.State, j.legacy = stateRunning, true
			j.Result, j.Cancelling = "running", s.cancelled(j.Name)
			return
		}
		end()
		return
	}
	switch {
	case j.State == stateEnded:
		end()
	case j.State == stateCopying && !s.cancelled(j.Name):
		j.Result, j.Why = "waiting", "its folder is being copied"
	case j.State == stateCopying:
		end()
	case (j.State == stateWaiting || j.State == stateStarting && !alive) && s.cancelled(j.Name):
		end()
	case j.State == stateWaiting, j.State == stateStarting && !alive:
		j.State, j.Result = stateWaiting, "waiting"
	case alive:
		j.Result, j.Cancelling = "running", s.cancelled(j.Name)
	default:
		end()
	}
}

// List returns the jobs, newest first, with Result always filled in.
func (s Store) List() ([]Job, error) {
	entries, err := os.ReadDir(filepath.Join(s.Dir, "jobs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var all []Job
	for _, e := range entries {
		if j, err := s.get(e.Name()); err == nil {
			all = append(all, j)
		} // else not a job, or one that never got to start
	}
	slices.SortStableFunc(all, func(a, b Job) int { return b.Created.Compare(a.Created) })
	return all, nil
}

// anyLive is the name of a job that runs or waits, or empty.
func (s Store) anyLive() (string, error) {
	all, err := s.List()
	for _, j := range all {
		if j.live() && !s.abandoned(j) {
			return j.Name, nil
		}
	}
	return "", err
}

func (s Store) abandoned(j Job) bool {
	return j.State == stateCopying && time.Since(j.Created) > staleCopy
}

// newJob makes the folder of a job and names it. The lock is held.
func (s Store) newJob(project string, taken, names map[string]bool) (Job, error) {
	now := time.Now()
	j := Job{Project: project, State: stateCopying, Created: now, Folder: "projects/" + project}
	stem := project + "-" + now.Format("0102-150405")
	j.Name = stem
	for n := 2; ; n++ {
		if !names[j.Name] { // a container already bears it
			err := os.Mkdir(s.jobDir(j.Name), 0o700)
			if err == nil {
				break
			}
			if !errors.Is(err, fs.ErrExist) {
				return j, err
			}
		}
		j.Name = fmt.Sprintf("%s-%d", stem, n)
	}
	if err := os.MkdirAll(s.Path(j), 0o700); err != nil {
		return j, err
	}
	if taken[j.Folder] {
		if err := s.ownFolder(&j); err != nil {
			return j, err
		}
	}
	return j, os.WriteFile(s.outputPath(j.Name), nil, 0o600)
}

// ownFolder gives a job a copy of the files in its folder, so that nothing
// sent or written there later changes what it works on. The lock is held.
func (s Store) ownFolder(j *Job) error {
	if j.Copy {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, copies), 0o700); err != nil {
		return err
	}
	to := copies + "/" + j.Name
	if err := removeAll(filepath.Join(s.Dir, to)); err != nil { // half of one, from a cut
		return err
	}
	if err := clone(s.Path(*j), filepath.Join(s.Dir, to)); err != nil {
		return fmt.Errorf("the project folder could not be copied: %w", err)
	}
	j.Copy, j.Folder = true, to
	return nil
}

// Reserve names a new job and gives it the folder to send its files to: the
// project's own, or a copy of it while another job may be using that one.
func (s Store) Reserve(project string) (Job, error) {
	return s.reserve(project, nil, nil, nil)
}

func (s Store) reserve(project string, names, busy map[string]bool, mark func(*Job)) (Job, error) {
	if !validName.MatchString(project) {
		return Job{}, errors.New("invalid project name")
	}
	unlock, err := s.lock()
	if err != nil {
		return Job{}, err
	}
	defer unlock()
	all, err := s.List()
	if err != nil {
		return Job{}, err
	}
	taken := maps.Clone(busy)
	if taken == nil {
		taken = map[string]bool{}
	}
	for _, j := range all {
		// One cancelled during its upload is still written to.
		if (j.live() || s.uploading(j)) && !s.abandoned(j) {
			taken[j.Folder] = true
		}
	}
	j, err := s.newJob(project, taken, names)
	if err != nil {
		return j, err
	}
	if mark != nil {
		mark(&j)
	}
	return j, s.save(j)
}

// uploading is a job cancelled while its files were still arriving.
func (s Store) uploading(j Job) bool {
	raw, err := s.load(j.Name)
	return err == nil && raw.State == stateCopying && time.Since(raw.Created) < staleCopy
}

// Forget undoes Reserve, for an upload that failed.
func (s Store) Forget(name string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	j, err := s.load(name)
	if err != nil {
		return err
	}
	if j.State != stateCopying {
		return errors.New("the job is already in line")
	}
	return s.drop(j)
}

// queueWait is how long Queue waits to say whether the job began, and
// startWait how long one who asked to wait does: an image may have to be
// downloaded first.
const (
	queueWait = 10 * time.Second
	startWait = 20 * time.Minute
)

// CheckMemory refuses a job that asks for what this Mac cannot give. 0 asks
// for nothing.
func (s Store) CheckMemory(memory int64) error {
	return checkMemory(memory, jobsMemory(s.machine().Memory(), 0))
}

func checkMemory(memory, usable int64) error {
	switch {
	case memory < 0, memory > 0 && memory < 64<<20:
		return errors.New("a job needs at least 0.07 GB of memory")
	case memory > usable:
		return fmt.Errorf("this Mac has %s of memory for jobs, and %s were asked for", gigabytes(usable), gigabytes(memory))
	}
	return nil
}

// Options are what a job may be queued with, besides its command.
type Options struct {
	Keep bool // a container job's container stays until "clean"
	// Wait waits until a container job's command starts, and fails when it
	// cannot.
	Wait bool
}

// Queue puts a reserved job in line and answers when it runs, or why it
// waits. memory is what the person asked for, in bytes, or 0.
func (s Store) Queue(name string, command []string, memory int64, options ...Options) (Job, error) {
	var o Options
	if len(options) > 0 {
		o = options[0]
	}
	if len(command) == 0 {
		return Job{}, errors.New("a command is required")
	}
	reserved, err := s.load(name)
	if err != nil {
		return Job{}, err
	}
	usable := jobsMemory(s.machine().Memory(), 0)
	if reserved.Image != "" {
		usable = s.boxRoom(reserved) // containers have less than the Mac
	}
	if err := checkMemory(memory, usable); err != nil {
		return Job{}, err
	}
	var cancelled bool
	err = s.change(name, func(j *Job) error {
		if j.State != stateCopying {
			return errors.New("the job is already in line")
		}
		if cancelled = s.cancelled(name); cancelled {
			j.State, j.Result, j.Ended, j.Tidied = stateEnded, "cancelled", time.Now(), true
			return nil
		}
		j.Command, j.State, j.Queued, j.Keep = command, stateWaiting, time.Now(), o.Keep
		need, disk := s.expect(*j, firstMemory(usable))
		if memory > 0 {
			need, j.Asked = memory, memory
		}
		if j.NeedMemory = need; j.Image != "" {
			j.NeedDisk = disk
		}
		return nil
	})
	if err != nil {
		return Job{}, err
	}
	if cancelled {
		return Job{}, errors.New("the job was cancelled while its files were copied")
	}
	// The job is in line whether or not a dispatcher could be started now: the
	// next command tries again.
	if err := s.kick(); err != nil && s.Err != nil {
		fmt.Fprintln(s.Err, "tentacles:", err)
	}
	wait := queueWait
	if o.Wait && reserved.Image != "" {
		wait = startWait
	}
	for end := time.Now().Add(wait); ; time.Sleep(50 * time.Millisecond) {
		j, err := s.get(name)
		if err != nil {
			return j, err
		}
		pending := j.State == stateWaiting && j.Why == "" || o.Wait && j.Image != "" && (j.State == stateStarting || j.Making && j.State == stateRunning)
		if pending && time.Now().Before(end) {
			continue
		}
		if why, failed := strings.CutPrefix(j.Result, "failed: "); o.Wait && failed && j.Started.IsZero() {
			return j, fmt.Errorf("%s could not start: %s", name, why)
		}
		return j, nil
	}
}

// Ready and Start are how an older command starts a job: one at a time, and
// only when nothing else runs or waits.
func (s Store) Ready(project string) error {
	if !validName.MatchString(project) {
		return errors.New("invalid project name")
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if name, err := s.anyLive(); err != nil || name != "" {
		return cmp.Or(err, error(busyError(name)))
	}
	return os.MkdirAll(filepath.Join(s.Dir, "projects", project), 0o700)
}

// Start runs command in the project's folder and returns without waiting.
func (s Store) Start(project string, command []string) (string, error) {
	if !validName.MatchString(project) || len(command) == 0 {
		return "", errors.New("a project and a command are required")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "projects", project)); err != nil {
		return "", err
	}
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if name, err := s.anyLive(); err != nil || name != "" {
		return "", cmp.Or(err, error(busyError(name)))
	}
	j, err := s.newJob(project, nil, nil)
	if err != nil {
		return "", err
	}
	j.Command, j.Queued = command, j.Created
	j.NeedMemory, _ = s.expect(j, firstMemory(jobsMemory(s.machine().Memory(), 0)))
	if err := s.spawn(&j); err != nil {
		return "", err
	}
	return j.Name, s.kick() // someone has to watch it
}

// spawn starts the supervisor of a job, which inherits the lock that says it
// lives. The store's lock is held.
func (s Store) spawn(j *Job) error {
	alive, err := os.OpenFile(s.alivePath(j.Name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer alive.Close()
	if err := syscall.Flock(int(alive.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("%s is already being run: %w", j.Name, err)
	}
	j.State, j.Started, j.Why = stateStarting, time.Now(), ""
	if err := s.save(*j); err != nil {
		return err
	}
	out, err := os.OpenFile(s.outputPath(j.Name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := detach(s.Supervise, j.Name, out, alive); err != nil {
		j.State, j.Result, j.Ended = stateEnded, "failed: "+err.Error(), time.Now()
		return errors.Join(err, s.save(*j))
	}
	return nil
}

// Logs copies a job's output, or the latest job's when name is empty. With
// follow it returns when the job ends. A tail of 0 means everything.
func (s Store) Logs(w io.Writer, name string, tail int, follow bool) error {
	if name == "" {
		all, err := s.List()
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return errors.New("no jobs yet")
		}
		name = all[0].Name
		if i := slices.IndexFunc(all, func(j Job) bool { return !j.Started.IsZero() }); i >= 0 {
			name = all[i].Name
		}
	}
	if _, err := s.load(name); err != nil {
		return err
	}
	f, err := os.Open(s.outputPath(name))
	if err != nil {
		return err
	}
	defer f.Close()
	if tail > 0 {
		if err := seekTail(f, tail); err != nil {
			return err
		}
	}
	said := ""
	for {
		// Asked before copying, so the last lines are never missed.
		j, err := s.get(name)
		if err != nil {
			return err
		}
		if now := j.status(); now != j.Result && now != said && s.Err != nil {
			fmt.Fprintln(s.Err, now)
			said = now
		}
		if _, err := io.Copy(w, f); err != nil {
			return err
		}
		if !follow || !j.live() {
			return s.rest(w, f, name)
		}
		if j.State == stateWaiting {
			if err := s.kick(); err != nil {
				return err
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// rest writes what a follower of an output has not had, when the output was
// saved again meanwhile: from where the two begin to differ.
func (s Store) rest(w io.Writer, had *os.File, name string) error {
	now, err := os.Open(s.outputPath(name))
	if err != nil {
		return nil // nothing newer to tell
	}
	defer now.Close()
	a, aerr := had.Stat()
	b, berr := now.Stat()
	if aerr != nil || berr != nil || os.SameFile(a, b) {
		return nil
	}
	if _, err := had.Seek(0, io.SeekStart); err != nil {
		return err
	}
	old, fresh := bufio.NewReader(had), bufio.NewReader(now)
	var same int64
	for {
		x, xerr := old.ReadByte()
		y, yerr := fresh.ReadByte()
		if xerr != nil || yerr != nil || x != y {
			break
		}
		same++
	}
	if _, err := now.Seek(same, io.SeekStart); err != nil {
		return err
	}
	_, err = io.Copy(w, now)
	return err
}

// status is the state of a job with why, when there is a why.
func (j Job) status() string {
	switch {
	case j.Result == "waiting" && j.Why != "":
		return "waiting: " + j.Why
	case j.Paused:
		return "paused: " + j.Why
	case j.State == stateStarting && j.Why != "":
		return "starting: " + j.Why
	case j.Making && j.State == stateRunning:
		return "starting"
	case j.OOM:
		return j.Result + ", out of memory"
	}
	return j.Result
}

// seekTail moves f to the start of its last n lines.
func seekTail(f *os.File, n int) error {
	pos, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	buf, last := make([]byte, 32*1024), true
	for pos > 0 {
		size := min(int64(len(buf)), pos)
		pos -= size
		if _, err := f.ReadAt(buf[:size], pos); err != nil {
			return err
		}
		for i := size - 1; i >= 0; i-- {
			if buf[i] == '\n' && !last {
				if n--; n == 0 {
					_, err := f.Seek(pos+i+1, io.SeekStart)
					return err
				}
			}
			last = false
		}
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

func (s Store) Print(w io.Writer) error {
	all, err := s.List()
	if err != nil {
		return err
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	// The image has a column only when some job has one.
	images := slices.ContainsFunc(all, func(j Job) bool { return j.Image != "" })
	head := "JOB\tSTATE\tSTARTED\tCOMMAND"
	if images {
		head += "\tIMAGE"
	}
	fmt.Fprintln(t, head)
	oneLine := strings.NewReplacer("\n", " ", "\t", " ")
	for _, j := range all {
		cmd := strings.Join(j.Command, " ")
		if r := []rune(cmd); len(r) > 60 {
			cmd = string(r[:59]) + "…"
		}
		started := ""
		if !j.Started.IsZero() {
			started = j.Started.Format("Jan 2 15:04")
		}
		// A long reason would widen every line: "logs" and the app have it all.
		state := oneLine.Replace(j.status())
		if r := []rune(state); len(r) > 80 {
			state = string(r[:79]) + "…"
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s", j.Name, state, started, oneLine.Replace(cmd))
		if images {
			line += "\t" + j.Image
		}
		fmt.Fprintln(t, line)
	}
	return t.Flush()
}

// Cancel asks one job to stop, and kills it if it does not. One that waits is
// taken out of the line.
func (s Store) Cancel(name string, grace time.Duration) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	j, err := s.get(name)
	if err == nil && !j.live() {
		err = fmt.Errorf("%s is not running", name)
	}
	var unwritten error
	if err == nil {
		// Written first, so that the supervisor knows why the job ended. A disk
		// that takes no writes does not keep a running job alive.
		unwritten = os.WriteFile(s.cancelPath(name), nil, 0o600)
	}
	if err == nil && j.State == stateWaiting {
		j.State, j.Result, j.Ended, j.Why = stateEnded, "cancelled", time.Now(), ""
		err = s.save(j)
	}
	unlock()
	if err != nil || j.State == stateEnded || j.State == stateCopying {
		return cmp.Or(err, unwritten)
	}
	if j.Image != "" && j.State == stateRunning {
		cancelContainer(s, j)
	}
	s.signal(name, syscall.SIGCONT) // a paused one would not hear
	s.signal(name, syscall.SIGTERM)
	over := func() bool {
		now, err := s.get(name)
		return err == nil && !now.live() && len(s.tree(name)) == 0
	}
	for end := time.Now().Add(grace); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if over() {
			return unwritten
		}
		s.signal(name, syscall.SIGCONT) // in case it was paused just now
	}
	s.kill(name)
	if j.Image != "" {
		cancelContainer(s, j)
	}
	return unwritten
}

// removeAll also deletes folders that a job left read-only, as Go's module
// cache is. It never follows a link.
func removeAll(dir string) error {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// drop deletes a job's files and its own copy. The lock is held.
func (s Store) drop(j Job) error {
	if j.Copy {
		if j.Folder != copies+"/"+j.Name || !validName.MatchString(j.Name) {
			return fmt.Errorf("unexpected folder, not deleted: %s", j.Folder)
		}
		if err := removeAll(s.Path(j)); err != nil {
			return err
		}
	}
	return os.RemoveAll(s.jobDir(j.Name))
}

// Clean deletes finished jobs with their output and, if asked, the project
// copies with everything the jobs wrote in them. It never touches a job that
// runs or waits. Without projects, a job that ran in a folder of its own
// stays, with its results: kept says how many did. One that cannot be deleted
// does not stop the others.
func (s Store) Clean(projects bool) (kept int, err error) {
	gone, err := s.dropContainers()
	kept, idle, cerr := s.clean(projects, gone)
	err = errors.Join(err, cerr)
	// Outside the lock, which other commands wait for: it may take minutes.
	if sup, ok := s.supplier(); ok && idle { // an image on its way stays
		if said, perr := s.docker(sup.Bin).prune(); perr == nil && said != "" && s.Err != nil {
			fmt.Fprintln(s.Err, said)
		}
	}
	return kept, err
}

// clean is Clean under the lock. gone are the container jobs whose containers
// are out of the way. idle is true when no job is starting.
func (s Store) clean(projects bool, gone map[string]bool) (kept int, idle bool, err error) {
	unlock, err := s.lock()
	if err != nil {
		return 0, false, err
	}
	defer unlock()
	all, err := s.List()
	if err != nil {
		return 0, false, err
	}
	// A job whose container stays, or was not looked at, keeps its files.
	var failed error
	stuck := map[string]bool{}
	for _, j := range all {
		stuck[j.Name] = j.Image != "" && j.State == stateEnded && !gone[j.Name]
	}
	busy := map[string]bool{}
	starting := false
	for _, j := range all {
		starting = starting || j.State == stateStarting || j.Making && j.State == stateRunning
		switch {
		case j.live() && !s.abandoned(j):
			busy[j.Project] = true
		case stuck[j.Name]:
		case s.uploading(j):
			// Cancelled, and its sender long gone: the place is given back.
			if fi, err := os.Stat(s.cancelPath(j.Name)); err == nil && time.Since(fi.ModTime()) > time.Hour {
				failed = errors.Join(failed, s.drop(j))
			}
		case !projects && j.Copy && !j.Started.IsZero():
			kept++
			if j.Image != "" && !j.Tidied {
				failed = errors.Join(failed, s.markTidied(j.Name))
			}
		default:
			failed = errors.Join(failed, s.drop(j))
		}
	}
	unknown, err := s.sweep()
	failed = errors.Join(failed, err)
	if !projects {
		return kept, !starting, failed
	}
	dirs, err := os.ReadDir(filepath.Join(s.Dir, "projects"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return kept, !starting, errors.Join(failed, err)
	}
	for _, d := range dirs {
		// A job nobody can read may be working in the folder of its project,
		// which only its name still tells.
		theirs := slices.ContainsFunc(unknown, func(job string) bool { return strings.HasPrefix(job, d.Name()+"-") })
		if validName.MatchString(d.Name()) && !busy[d.Name()] && !theirs {
			failed = errors.Join(failed, removeAll(filepath.Join(s.Dir, "projects", d.Name())))
		}
	}
	return kept, !starting, failed
}

// sweep removes what a cut left and no job knows: half made job folders and
// copies. unknown are the jobs that are there but cannot be read: they keep
// what is theirs. The lock is held, under which jobs are made.
func (s Store) sweep() (unknown []string, failed error) {
	known := map[string]bool{}
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "jobs"))
	for _, e := range entries {
		j, err := s.load(e.Name())
		if err == nil {
			if j.Copy {
				known[j.Folder] = true
			}
			continue
		}
		_, missing := os.Stat(filepath.Join(s.jobDir(e.Name()), "job.json"))
		if errors.Is(missing, fs.ErrNotExist) && !held(s.alivePath(e.Name())) {
			failed = errors.Join(failed, removeAll(s.jobDir(e.Name())))
			continue
		}
		unknown = append(unknown, e.Name())
		known[copies+"/"+e.Name()] = true // its copy bears its name
	}
	left, _ := os.ReadDir(filepath.Join(s.Dir, copies))
	for _, e := range left {
		if !known[copies+"/"+e.Name()] {
			failed = errors.Join(failed, removeAll(filepath.Join(s.Dir, copies, e.Name())))
		}
	}
	return unknown, failed
}

// Folder says where a job's results are, inside the store's folder: its own,
// or without a name the latest of the project, or the project folder. warning
// says that a later job used the same one.
func (s Store) Folder(project, name string) (folder, job, warning string, err error) {
	if !validName.MatchString(project) {
		return "", "", "", errors.New("invalid project name")
	}
	all, err := s.List()
	if err != nil {
		return "", "", "", err
	}
	i := slices.IndexFunc(all, func(j Job) bool {
		if name != "" {
			return j.Name == name
		}
		return j.Project == project && !j.Started.IsZero()
	})
	switch {
	case i < 0 && name != "":
		return "", "", "", fmt.Errorf("no such job: %s", name)
	case i < 0:
		return "projects/" + project, "", "", nil
	case all[i].Project != project:
		return "", "", "", fmt.Errorf("%s is of another project: %s", name, all[i].Project)
	}
	j := all[i]
	for _, later := range all[:i] { // newest first
		if later.Folder == j.Folder && !later.Started.IsZero() {
			warning = later.Name + " used the same folder later: the files may be its"
			break
		}
	}
	return j.Folder, j.Name, warning, nil
}

// past is what earlier runs that succeeded took.
type past struct {
	Memory int64     `json:"memory"`
	Disk   int64     `json:"disk,omitempty"`
	At     time.Time `json:"at"`
}

func (s Store) history() map[string]past {
	h := map[string]past{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "history.json")); err == nil {
		_ = json.Unmarshal(b, &h) // without it, jobs are new again
	}
	return h
}

// keys go from this very command to the project in general. A container job
// is another thing with each image.
func keys(j Job) [2]string {
	command, project := strings.Join(j.Command, "\x00"), j.Project
	if j.Image != "" {
		command, project = j.Image+"\x00"+command, j.Project+"|"+j.Image
	}
	sum := sha256.Sum256([]byte(command))
	return [2]string{j.Project + "|" + fmt.Sprintf("%x", sum[:8]), project}
}

// What a container job that never ran is expected to write and to download.
const (
	firstDisk  = 500_000_000
	firstImage = 2_000_000_000
)

func (s Store) expect(j Job, first int64) (memory, disk int64) {
	h := s.history()
	for _, k := range keys(j) {
		if p, ok := h[k]; ok {
			return max(128<<20, p.Memory+p.Memory/5), max(50_000_000, p.Disk+p.Disk/5)
		}
	}
	return first, firstDisk
}

// learn remembers what a finished job took. One that failed or was cut may
// have been far from its peak, unless it ran out of memory. The lock is held.
func (s Store) learn(j Job) {
	if j.Result != "succeeded" && !j.OOM || j.PeakMemory == 0 {
		return
	}
	h, now := s.history(), time.Now()
	for i, k := range keys(j) {
		p := past{Memory: j.PeakMemory, Disk: j.Disk, At: now}
		if j.OOM { // it wanted more than it got
			p.Memory = max(p.Memory, j.Cap) * 3 / 2
		}
		if i == 1 { // the general one covers the largest
			p.Memory, p.Disk = max(p.Memory, h[k].Memory), max(p.Disk, h[k].Disk)
		}
		h[k] = p
	}
	for k, p := range h {
		if now.Sub(p.At) > 90*24*time.Hour {
			delete(h, k)
		}
	}
	_ = writeJSON(filepath.Join(s.Dir, "history.json"), h)
}

func (s Store) markTidied(name string) error {
	j, err := s.load(name) // the lock is held
	if err != nil {
		return err
	}
	j.Tidied = true
	return s.save(j)
}
