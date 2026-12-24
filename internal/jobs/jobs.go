// Package jobs runs one job at a time on the borrowed Mac and remembers how
// each one ended.
package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

type Job struct {
	Name    string    `json:"name"`
	Project string    `json:"project"`
	Command []string  `json:"command"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	PID     int       `json:"pid,omitempty"` // also the process group
	Result  string    `json:"result,omitempty"`
	// Cancelling is true while a running job is being asked to stop.
	Cancelling bool `json:"-"`
}

// Store keeps jobs and project copies under Dir.
type Store struct {
	Dir string
	// Supervise is the command that runs Supervise in a new process; the
	// job's name is added to it.
	Supervise []string
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

func (s Store) projectDir(p string) string    { return filepath.Join(s.Dir, "projects", p) }
func (s Store) jobDir(name string) string     { return filepath.Join(s.Dir, "jobs", name) }
func (s Store) outputPath(name string) string { return filepath.Join(s.jobDir(name), "output.log") }

// cancelPath exists once someone asked for the job to be cancelled.
func (s Store) cancelPath(name string) string { return filepath.Join(s.jobDir(name), "cancel") }

func (s Store) cancelled(name string) bool {
	_, err := os.Stat(s.cancelPath(name))
	return err == nil
}

// lock takes the only job slot. The supervisor inherits the open file, so the
// slot frees itself however the supervisor dies.
func (s Store) lock() (*os.File, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "running"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		name, _ := io.ReadAll(f)
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, busyError(name)
		}
		return nil, err
	}
	return f, nil
}

// lockSoon is lock for someone who wants the slot: whoever only looks at the
// jobs takes it for an instant, so it waits a little before giving up.
func (s Store) lockSoon() (*os.File, error) {
	for end := time.Now().Add(300 * time.Millisecond); ; time.Sleep(10 * time.Millisecond) {
		f, err := s.lock()
		var busy busyError
		if !errors.As(err, &busy) || time.Now().After(end) {
			return f, err
		}
	}
}

type busyError string

func (e busyError) Error() string { return "a job is already running: " + string(e) }

// running is the name of the job in the slot, or empty.
func (s Store) running() (string, error) {
	f, err := s.lock()
	var busy busyError
	if errors.As(err, &busy) {
		return string(busy), nil
	}
	if err != nil {
		return "", err
	}
	return "", f.Close()
}

// Ready checks that a job could start and makes the project's folder.
func (s Store) Ready(project string) error {
	if !validName.MatchString(project) {
		return errors.New("invalid project name")
	}
	f, err := s.lockSoon()
	if err != nil {
		return err
	}
	defer f.Close()
	return os.MkdirAll(s.projectDir(project), 0o700)
}

// Start runs command in the project's folder and returns without waiting.
func (s Store) Start(project string, command []string) (string, error) {
	if !validName.MatchString(project) || len(command) == 0 {
		return "", errors.New("a project and a command are required")
	}
	if _, err := os.Stat(s.projectDir(project)); err != nil {
		return "", err
	}
	slot, err := s.lockSoon()
	if err != nil {
		return "", err
	}
	defer slot.Close()
	now := time.Now()
	j := Job{Name: project + "-" + now.Format("0102-150405"), Project: project, Command: command, Started: now}
	if err := os.MkdirAll(filepath.Join(s.Dir, "jobs"), 0o700); err != nil {
		return "", err
	}
	if err := os.Mkdir(s.jobDir(j.Name), 0o700); err != nil {
		return "", err
	}
	if err := s.save(j); err != nil {
		return "", err
	}
	if err := errors.Join(slot.Truncate(0), writeAt(slot, j.Name)); err != nil {
		return "", err
	}
	out, err := os.OpenFile(s.outputPath(j.Name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()
	c := exec.Command(s.Supervise[0], append(slices.Clone(s.Supervise[1:]), j.Name)...)
	c.Stdout, c.Stderr = out, out
	c.ExtraFiles = []*os.File{slot}
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // outlives the SSH session
	if err := c.Start(); err != nil {
		return "", err
	}
	return j.Name, c.Process.Release()
}

func writeAt(f *os.File, s string) error {
	_, err := f.WriteAt([]byte(s), 0)
	return err
}

// Run runs a job to its end. Start calls it in a process of its own.
func (s Store) Run(name string) error {
	syscall.CloseOnExec(3) // the slot belongs to this process, not to the job
	j, err := s.load(name)
	if err != nil {
		return err
	}
	// A login shell sets PATH the way the user's own Terminal does.
	c := exec.Command("/bin/zsh", append([]string{"-lc", `exec "$@"`, "job"}, j.Command...)...)
	c.Dir = s.projectDir(j.Project)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = c.Start(); err == nil {
		j.PID = c.Process.Pid
		if err := s.save(j); err != nil {
			fmt.Fprintln(os.Stderr, "tentacles:", err)
		}
		err = c.Wait()
		// Whatever the job left behind would run without a slot.
		_ = syscall.Kill(-j.PID, syscall.SIGKILL)
	}
	j.Ended, j.Result = time.Now(), result(err)
	if s.cancelled(j.Name) {
		j.Result = "cancelled"
	}
	return s.save(j)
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

func (s Store) save(j Job) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	p := filepath.Join(s.jobDir(j.Name), "job.json")
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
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
	return j, json.Unmarshal(b, &j)
}

// List returns the jobs, newest first, with Result always filled in.
func (s Store) List() ([]Job, error) {
	running, err := s.running()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(s.Dir, "jobs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var all []Job
	for _, e := range entries {
		j, err := s.load(e.Name())
		if err != nil {
			continue // not a job, or one that never got to start
		}
		if j.Result == "" {
			switch {
			case j.Name == running:
				j.Result, j.Cancelling = "running", s.cancelled(j.Name)
			case s.cancelled(j.Name):
				j.Result = "cancelled"
			default:
				j.Result = "interrupted"
			}
		}
		all = append(all, j)
	}
	slices.SortFunc(all, func(a, b Job) int { return b.Started.Compare(a.Started) })
	return all, nil
}

func (s Store) Print(w io.Writer) error {
	all, err := s.List()
	if err != nil {
		return err
	}
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "JOB\tSTATE\tSTARTED\tCOMMAND")
	for _, j := range all {
		cmd := strings.Join(j.Command, " ")
		if r := []rune(cmd); len(r) > 60 {
			cmd = string(r[:59]) + "…"
		}
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", j.Name, j.Result, j.Started.Format("Jan 2 15:04"), strings.ReplaceAll(cmd, "\n", " "))
	}
	return t.Flush()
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
	for {
		running := ""
		if follow {
			// Asked before copying, so the last lines are never missed.
			if running, err = s.running(); err != nil {
				return err
			}
		}
		if _, err := io.Copy(w, f); err != nil {
			return err
		}
		if running != name {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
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

// Cancel asks a running job to stop and kills it if it does not.
func (s Store) Cancel(name string, grace time.Duration) error {
	j, err := s.load(name)
	if err != nil {
		return err
	}
	isRunning := func() bool { r, err := s.running(); return err == nil && r == name }
	if !isRunning() || j.PID == 0 {
		return fmt.Errorf("%s is not running", name)
	}
	// Written first, so that the supervisor knows why the job ended.
	if err := os.WriteFile(s.cancelPath(name), nil, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "tentacles:", err) // cancel all the same
	}
	_ = syscall.Kill(-j.PID, syscall.SIGTERM)
	for end := time.Now().Add(grace); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if !isRunning() {
			return nil
		}
	}
	if isRunning() {
		return syscall.Kill(-j.PID, syscall.SIGKILL)
	}
	return nil
}

// Clean deletes finished jobs with their output and, if asked, the project
// copies with everything the jobs wrote in them.
func (s Store) Clean(projects bool) error {
	slot, err := s.lock()
	if err != nil {
		return err
	}
	defer slot.Close()
	if err := os.RemoveAll(filepath.Join(s.Dir, "jobs")); err != nil {
		return err
	}
	if !projects {
		return nil
	}
	dirs, err := os.ReadDir(filepath.Join(s.Dir, "projects"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, d := range dirs {
		if err := os.RemoveAll(s.projectDir(d.Name())); err != nil {
			return err
		}
	}
	return nil
}
