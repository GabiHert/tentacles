package remote

// The actions that return data. Each has one implementation, shared by the
// app, which shows the result itself, and by the command, which prints it.

import (
	"context"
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
	"sync"
	"time"

	"tentacles/internal/extensions"
	homedir "tentacles/internal/home"
	"tentacles/internal/report"
)

const maxReply = 4 << 20 // bytes kept of what a command prints

// tail keeps the end of what is written to it.
type tail struct {
	b   []byte
	max int
}

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[:copy(t.b, t.b[len(t.b)-t.max:])]
	}
	return len(p), nil
}

func (t *tail) String() string { return string(t.b) }

// capture runs a script there and prints nothing.
func (r Client) capture(ctx context.Context, script string) (stdout, stderr string, err error) {
	err = r.over(ctx, func(ctx context.Context, via route) (string, error) {
		out, errOut := &tail{max: maxReply}, &tail{max: 64 << 10}
		c := r.command(ctx, via, script)
		c.Stdout, c.Stderr = out, errOut
		err := classify(c.Run(), errOut.String())
		stdout, stderr = out.String(), errOut.String()
		return stderr, err
	})
	return stdout, stderr, err
}

// print shows what a command wrote aside, where the command line expects it.
func (r Client) print(stderr string) {
	if r.Err != nil && stderr != "" {
		io.WriteString(r.Err, stderr)
	}
}

func (r Client) say(line string) {
	if r.Out != nil {
		fmt.Fprintln(r.Out, line)
	}
}

// forwarded is capture for the command line: what went wrong is printed.
func (r Client) forwarded(ctx context.Context, script string) (string, error) {
	out, stderr, err := r.capture(ctx, script)
	r.print(stderr)
	return out, err
}

// Report asks the Mac how it is doing.
func (r Client) Report(ctx context.Context) (*report.Report, error) {
	out, stderr, err := r.repeatable().capture(ctx, tentaclesBin+" report")
	if err != nil {
		// Killed by us: its exit code says nothing about the Mac.
		switch ctx.Err() {
		case context.DeadlineExceeded:
			return nil, failure(ErrNoAnswer, lastLine(stderr))
		case context.Canceled:
			return nil, ctx.Err()
		}
		var e *Error
		if errors.As(err, &e) && strings.Contains(stderr, "unknown command: report") {
			e.Kind, e.text = ErrTooOld, ErrTooOld.Error()
		}
		return nil, err
	}
	var got report.Report
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		return nil, fmt.Errorf("the report from the other Mac cannot be read: %w", err)
	}
	return &got, nil
}

// Output returns the last lines a job printed; a tail of 0 means all of them,
// up to a few megabytes.
func (r Client) Output(ctx context.Context, name string, lines int) (string, error) {
	out, _, err := r.repeatable().capture(ctx, job("logs", fmt.Sprintf("--tail=%d", lines), "--follow=false", "--", name))
	return out, err
}

// ShellCommand runs a command line typed as one string.
func ShellCommand(text string) []string { return []string{"sh", "-c", text} }

// StartJob copies the project folder, puts cmd in line there and returns the
// name of the job.
func (r Client) StartJob(ctx context.Context, cmd []string) (string, error) {
	q, err := r.QueueJob(ctx, cmd)
	return q.Name, err
}

// QueueJob is StartJob that also says whether the job runs or why it waits.
func (r Client) QueueJob(ctx context.Context, cmd []string) (report.Queued, error) {
	q, _, err := r.startJob(ctx, cmd, false)
	return q, err
}

// Run is StartJob for the command line.
func (r Client) Run(ctx context.Context, cmd []string) error {
	q, stderr, err := r.startJob(ctx, cmd, r.Wait)
	r.print(stderr)
	if err == nil {
		r.say(q.Name)
		if q.Why != "" {
			r.print("waiting: " + q.Why + "\n")
		}
		if r.Image != "" {
			r.print("only /app stays: what the job writes elsewhere goes with its container\n")
		}
	}
	return err
}

// unknown says that the other Mac is too old to know a job command.
func unknown(stderr, command string) bool {
	return strings.Contains(stderr, "unknown job command: "+command)
}

// jobsFolder is a folder that jobs work in there, inside the home folder. It
// goes into command lines, so nothing else is taken.
var jobsFolder = regexp.MustCompile(`^\.tentacles/projects/(\.copies/)?[a-z0-9][a-z0-9_.-]*$`)

func checkFolder(folder string) error {
	if !jobsFolder.MatchString(folder) || strings.Contains(folder, "..") {
		return fmt.Errorf("the other Mac named an unexpected folder: %q", folder)
	}
	return nil
}

// errNoImages is a Mac from before container jobs.
func errNoImages() error {
	e := failure(ErrTooOld, "")
	e.text = "tentacles on that Mac is too old to run containers: update it, with tentacles deploy"
	return e
}

// containerExtensions are the extensions there are that run containers, for
// the Mac to say what is missing.
func containerExtensions() (string, error) {
	dir, err := extensions.Dir()
	if err != nil {
		return "", err
	}
	all, err := extensions.List(dir)
	var names []string
	for _, e := range all {
		if e.Containers {
			names = append(names, e.Name)
		}
	}
	return strings.Join(names, ","), err
}

// startJob reserves a place, copies the project there and queues the job. wait
// waits for a container job's command to start.
func (r Client) startJob(ctx context.Context, cmd []string, wait bool) (q report.Queued, stderr string, err error) {
	dir, err := r.projectDir()
	if err != nil {
		return q, "", err
	}
	project, err := ProjectName(dir)
	if err != nil {
		return q, "", err
	}
	// Warnings are kept from every step, also from those that work.
	var warnings strings.Builder
	// The memory goes along, to be refused before anything is copied.
	var memory []string
	if r.Memory > 0 {
		memory = []string{fmt.Sprintf("--memory=%g", r.Memory)}
	}
	var box []string
	if r.Image != "" {
		known, err := containerExtensions()
		if err != nil {
			return q, "", err
		}
		box = []string{"--image=" + r.Image, "--containers=" + known}
	}
	// A place cut off before it was named here is never used, and is given up.
	out, said, err := r.repeatable().capture(ctx, job("reserve", slices.Concat(box, memory, []string{project})...))
	if err != nil && r.Image != "" && (unknown(said, "reserve") || strings.Contains(said, "not defined: -image")) {
		return q, "", errNoImages()
	}
	if err != nil && unknown(said, "reserve") {
		return r.startOneAtATime(ctx, dir, project, cmd)
	}
	warnings.WriteString(said)
	if err != nil {
		return q, warnings.String(), err
	}
	var place report.Reservation
	if err := json.Unmarshal([]byte(out), &place); err != nil {
		return q, warnings.String(), fmt.Errorf("the other Mac gave no place for the job: %w", err)
	}
	if err := checkFolder(place.Folder); err != nil {
		return q, warnings.String(), err
	}
	// forget gives the place back, also when this was given up on. The other
	// Mac refuses it for a job that did get in line.
	forget := func() {
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_, _, _ = r.repeatable().capture(undo, job("forget", place.Name))
	}
	said, err = r.upload(ctx, dir, place.Folder)
	warnings.WriteString(said)
	if err != nil {
		forget()
		return q, warnings.String(), err
	}
	flags := slices.Clone(memory)
	if r.Image != "" && r.Keep {
		flags = append(flags, "--keep")
	}
	if r.Image != "" && wait {
		flags = append(flags, "--wait")
	}
	queue := job("queue", append(append(flags, "--", place.Name), cmd...)...)
	out, said, err = r.capture(ctx, queue)
	if r.cut(err) && ctx.Err() == nil {
		out, said, err = r.queueAgain(ctx, place.Name, queue)
	}
	warnings.WriteString(said)
	if err != nil {
		// Cut off, it may or may not have got in line: it is left as it is.
		if !errors.Is(err, ErrNoAnswer) && !errors.Is(err, ErrKeyChanged) && ctx.Err() == nil {
			forget()
		}
		return q, warnings.String(), err
	}
	if err := json.Unmarshal([]byte(out), &q); err != nil {
		return q, warnings.String(), fmt.Errorf("the answer of the other Mac cannot be read: %w", err)
	}
	// Only a convenience: the job is in line whether or not this is saved.
	_ = saveProject(project, dir)
	return q, warnings.String(), nil
}

// cut says that a cable failed in the middle of a command, which may have run.
func (r Client) cut(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.cable
}

// queueAgain finishes a "job queue" whose answer was lost with the cable. The
// other Mac takes each name once, so the job can neither get in line twice nor
// be left out: if it says the job is there already, it is asked how it is.
func (r Client) queueAgain(ctx context.Context, name, queue string) (stdout, stderr string, err error) {
	r.noCable = true
	stdout, stderr, err = r.capture(ctx, queue)
	if err == nil || !strings.Contains(stderr, "already in line") {
		return stdout, stderr, err
	}
	q := report.Queued{Name: name, State: "waiting"}
	if got, err := r.Report(ctx); err == nil {
		for _, j := range got.Jobs {
			if j.Name == name {
				q.State, q.Why = j.State, j.Why
			}
		}
	}
	b, err := json.Marshal(q)
	return string(b), "", err
}

// startOneAtATime is for a Mac of the version before: it runs one job, and
// refuses while one runs.
func (r Client) startOneAtATime(ctx context.Context, dir, project string, cmd []string) (q report.Queued, stderr string, err error) {
	var warnings strings.Builder
	if r.Memory > 0 {
		warnings.WriteString("tentacles: --memory was ignored: that Mac runs one job at a time until it is updated\n")
	}
	_, said, err := r.repeatable().capture(ctx, job("ready", project))
	warnings.WriteString(said)
	if err != nil {
		return q, warnings.String(), err
	}
	said, err = r.upload(ctx, dir, home+"/projects/"+project)
	warnings.WriteString(said)
	if err != nil {
		return q, warnings.String(), err
	}
	out, said, err := r.capture(ctx, job("start", append([]string{project}, cmd...)...))
	warnings.WriteString(said)
	if err != nil {
		return q, warnings.String(), err
	}
	_ = saveProject(project, dir)
	return report.Queued{Name: strings.TrimSpace(out), State: "running"}, warnings.String(), nil
}

// upload mirrors the project folder into a folder there.
func (r Client) upload(ctx context.Context, dir, folder string) (stderr string, err error) {
	stderr, err = r.rsync(ctx, func(via route) ([]string, error) {
		return uploadArgs(ctx, dir, string(r.Host)+":"+folder+"/", via)
	})
	if err != nil {
		return stderr, fmt.Errorf("copying the project failed: %w", err)
	}
	return stderr, nil
}

// rsync copies files. Cut off with a cable, it goes on the usual way: the
// files that arrived whole stay, and the one that was on its way, which rsync
// keeps under another name until it is whole, is sent again.
func (r Client) rsync(ctx context.Context, args func(route) ([]string, error)) (stderr string, err error) {
	err = r.repeatable().over(ctx, func(ctx context.Context, via route) (string, error) {
		a, err := args(via)
		if err != nil {
			return "", err
		}
		errOut := &tail{max: 64 << 10}
		c := exec.CommandContext(ctx, "rsync", a...)
		c.Stderr, c.WaitDelay = errOut, waitDelay
		err = copyError(c.Run(), errOut.String())
		stderr = errOut.String()
		return stderr, err
	})
	return stderr, err
}

// CancelJob stops a job and keeps its output.
func (r Client) CancelJob(ctx context.Context, name string) error {
	_, _, err := r.capture(ctx, job("cancel", name))
	return err
}

// Cancel is CancelJob for the command line.
func (r Client) Cancel(ctx context.Context, name string) error {
	_, err := r.forwarded(ctx, job("cancel", name))
	return err
}

// CleanJobs deletes finished jobs and, if asked, the project copies.
func (r Client) CleanJobs(ctx context.Context, projects bool) error {
	_, _, err := r.repeatable().capture(ctx, job("clean", fmt.Sprintf("--projects=%t", projects)))
	return err
}

// Clean is CleanJobs for the command line.
func (r Client) Clean(ctx context.Context, projects bool) error {
	_, err := r.repeatable().forwarded(ctx, job("clean", fmt.Sprintf("--projects=%t", projects)))
	return err
}

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// PullTo brings a file or folder of a project there into Dir, at the same
// relative path. An empty project means the one named after Dir.
func (r Client) PullTo(ctx context.Context, project, path string) error {
	_, err := r.pull(ctx, project, path)
	return err
}

// Pull brings a file or folder a job produced back to the same place here.
func (r Client) Pull(ctx context.Context, path string) error {
	stderr, err := r.pull(ctx, "", path)
	r.print(stderr)
	return err
}

func (r Client) pull(ctx context.Context, project, path string) (stderr string, err error) {
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return "", errors.New("use a path inside the project, such as dist/ or model.pt")
	}
	dir, err := r.projectDir()
	if err != nil {
		return "", err
	}
	if project == "" {
		if project, err = ProjectName(dir); err != nil {
			return "", err
		}
	}
	if !projectName.MatchString(project) {
		return "", fmt.Errorf("invalid project name: %q", project)
	}
	// Where the results are: a job may have worked in a folder of its own.
	folder := home + "/projects/" + project
	args := []string{project}
	if r.Job != "" {
		args = append([]string{"--job=" + r.Job}, args...)
	}
	out, said, err := r.repeatable().capture(ctx, job("folder", args...))
	switch {
	case err != nil && unknown(said, "folder"): // an older Mac has one folder per project
		said = ""
		if r.Job != "" {
			said = "tentacles: --job was ignored: that Mac has one folder per project until it is updated\n"
		}
	case err != nil:
		return said, err
	case out != "":
		var f report.Folder
		if err := json.Unmarshal([]byte(out), &f); err != nil {
			return said, fmt.Errorf("the answer of the other Mac cannot be read: %w", err)
		}
		if err := checkFolder(f.Folder); err != nil {
			return said, err
		}
		folder = f.Folder
	}
	path = filepath.Clean(path)
	if strings.ContainsAny(path, " '\"\\$`*?[]()&;|<>\n") {
		return "", errors.New("the path has characters the copy does not accept")
	}
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o755); err != nil {
		return "", err
	}
	copied, err := r.rsync(ctx, func(via route) ([]string, error) {
		return []string{"-az", "-e", remoteShell(via),
			string(r.Host) + ":" + folder + "/" + path, filepath.Join(dir, filepath.Dir(path)) + "/"}, nil
	})
	return said + copied, err
}

// Check is whether one extension works there.
type Check struct {
	Name string
	OK   bool
	Log  string // the end of what a failing check printed
}

// CheckExtensions checks the named extensions, or every installed one. Those
// that are not installed are left out.
func (r Client) CheckExtensions(ctx context.Context, names ...string) ([]Check, error) {
	files := "*.sh"
	if len(names) > 0 {
		var quoted []string
		for _, n := range names {
			if !extensionName.MatchString(n) {
				return nil, fmt.Errorf("invalid extension name: %q", n)
			}
			quoted = append(quoted, n+".sh")
		}
		files = strings.Join(quoted, " ")
	}
	out, _, err := r.capture(ctx, "/bin/sh -c "+Quote(checkHead+loggedChecks+files+checkTail))
	var all []Check
	failed := false
	for line := range strings.Lines(out) {
		if text, ok := strings.CutPrefix(line, "| "); ok {
			if n := len(all); n > 0 {
				all[n-1].Log += strings.ToValidUTF8(text, "")
			}
			continue
		}
		if f := strings.Fields(line); len(f) == 2 && (f[0] == "ok" || f[0] == "FAILED") {
			all = append(all, Check{Name: f[1], OK: f[0] == "ok"})
			failed = failed || f[0] == "FAILED"
		}
	}
	// A failing check also fails the script: that is an answer, not an error.
	var e *Error
	if failed && errors.As(err, &e) && e.Kind == nil {
		err = nil
	}
	return all, err
}

var projectsMu sync.Mutex

func projectsPath() (string, error) {
	dir, err := homedir.Dir()
	return filepath.Join(dir, ".config", "tentacles", "projects.json"), err
}

// Projects maps each project sent from this Mac to the folder it came from.
func Projects() (map[string]string, error) {
	all := map[string]string{}
	path, err := projectsPath()
	if err != nil {
		return all, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return all, err
	}
	return all, json.Unmarshal(b, &all)
}

func saveProject(project, dir string) error {
	projectsMu.Lock()
	defer projectsMu.Unlock()
	path, err := projectsPath()
	if err != nil {
		return err
	}
	all, err := Projects()
	if err != nil {
		all = map[string]string{} // a broken file is replaced
	}
	all[project] = dir
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "projects-*") // made 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when the rename worked
	_, err = f.Write(append(b, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
