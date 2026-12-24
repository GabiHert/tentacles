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
	"strings"
	"sync"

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
	out, errOut := &tail{max: maxReply}, &tail{max: 64 << 10}
	c := r.ssh(ctx, script)
	c.Stdout, c.Stderr = out, errOut
	err = classify(c.Run(), errOut.String())
	return out.String(), errOut.String(), err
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
	out, stderr, err := r.capture(ctx, tentaclesBin+" report")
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
	out, _, err := r.capture(ctx, job("logs", fmt.Sprintf("--tail=%d", lines), "--follow=false", "--", name))
	return out, err
}

// ShellCommand runs a command line typed as one string.
func ShellCommand(text string) []string { return []string{"sh", "-c", text} }

// StartJob copies the project folder, starts cmd there and returns the name
// of the job.
func (r Client) StartJob(ctx context.Context, cmd []string) (string, error) {
	name, _, err := r.startJob(ctx, cmd)
	return name, err
}

// Run is StartJob for the command line.
func (r Client) Run(ctx context.Context, cmd []string) error {
	name, stderr, err := r.startJob(ctx, cmd)
	r.print(stderr)
	if err == nil {
		r.say(name)
	}
	return err
}

func (r Client) startJob(ctx context.Context, cmd []string) (name, stderr string, err error) {
	dir, err := r.projectDir()
	if err != nil {
		return "", "", err
	}
	project, err := ProjectName(dir)
	if err != nil {
		return "", "", err
	}
	// Warnings are kept from every step, also from those that work.
	var warnings strings.Builder
	_, said, err := r.capture(ctx, job("ready", project))
	warnings.WriteString(said)
	if err != nil {
		return "", warnings.String(), err
	}
	args, err := uploadArgs(ctx, dir, string(r.Host)+":"+home+"/projects/"+project+"/")
	if err != nil {
		return "", "", err
	}
	said, err = rsync(ctx, args)
	warnings.WriteString(said)
	if err != nil {
		return "", warnings.String(), fmt.Errorf("copying the project failed: %w", err)
	}
	out, said, err := r.capture(ctx, job("start", append([]string{project}, cmd...)...))
	warnings.WriteString(said)
	if err != nil {
		return "", warnings.String(), err
	}
	// Only a convenience: the job has started whether or not this is saved.
	_ = saveProject(project, dir)
	return strings.TrimSpace(out), warnings.String(), nil
}

func rsync(ctx context.Context, args []string) (stderr string, err error) {
	errOut := &tail{max: 64 << 10}
	c := exec.CommandContext(ctx, "rsync", args...)
	c.Stderr, c.WaitDelay = errOut, waitDelay
	err = copyError(c.Run(), errOut.String())
	return errOut.String(), err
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
	_, _, err := r.capture(ctx, job("clean", fmt.Sprintf("--projects=%t", projects)))
	return err
}

// Clean is CleanJobs for the command line.
func (r Client) Clean(ctx context.Context, projects bool) error {
	_, err := r.forwarded(ctx, job("clean", fmt.Sprintf("--projects=%t", projects)))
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
	path = filepath.Clean(path)
	if strings.ContainsAny(path, " '\"\\$`*?[]()&;|<>\n") {
		return "", errors.New("the path has characters the copy does not accept")
	}
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o755); err != nil {
		return "", err
	}
	return rsync(ctx, []string{"-az", "-e", remoteShell(),
		string(r.Host) + ":" + home + "/projects/" + project + "/" + path, filepath.Join(dir, filepath.Dir(path)) + "/"})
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
