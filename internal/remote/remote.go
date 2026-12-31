// Package remote runs jobs on a borrowed Mac over SSH.
package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	homedir "tentacles/internal/home"
	"tentacles/internal/report"
)

// SSH sessions do not load the shell profile, so paths are absolute.
const (
	tentaclesBin = "/usr/local/bin/tentacles"
	// home is relative to the job user's home folder.
	home = ".tentacles"
)

// Host is a borrowed Mac, as user@address.
type Host string

// Quote makes s one word for the remote shell.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func quoteAll(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = Quote(a)
	}
	return strings.Join(q, " ")
}

// waitDelay is how long a killed or finished command may still be waited for
// when something it started holds its output open.
const waitDelay = 5 * time.Second

// Strict, because a password or a project may follow: a changed host key is
// refused, whatever the person's own ssh configuration says.
var sshOptions = []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
	"-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=15"}

// options are the ones every ssh, scp and rsync without a terminal takes.
func options() []string { return append(isolation(), sshOptions...) }

// isolation keeps a run with TENTACLES_HOME, such as a test, away from the
// person's SSH configuration, known hosts and keys.
func isolation() []string {
	dir := os.Getenv("TENTACLES_HOME")
	if dir == "" {
		return nil
	}
	known := filepath.Join(dir, ".ssh", "known_hosts")
	if strings.Contains(known, " ") {
		known = `"` + known + `"`
	}
	// IdentitiesOnly keeps the keys of the person's agent from being offered.
	return []string{"-F", "none", "-o", "UserKnownHostsFile=" + known, "-o", "IdentitiesOnly=yes",
		"-i", filepath.Join(dir, ".ssh", "id_ed25519")}
}

// Client runs commands on one borrowed Mac.
type Client struct {
	Host Host
	Dir  string // local project folder
	Out  io.Writer
	Err  io.Writer
	// Password gives the password of the user there, for Deploy, Prepare,
	// LetIn and Extend. Nil asks for it in this terminal. It is called only
	// when the password is needed, and the Client zeroes what it returns, so
	// it must return a fresh copy each time.
	Password func() ([]byte, error)
	// Accepted, when set, is called once, when sudo there has taken the
	// password or needed none, and the work begins. It is not called when the
	// password is typed in a terminal.
	Accepted func()
	// Memory is how many GB a job started now needs, or 0 to let the Mac
	// guess. Job picks whose folder Pull reads; empty means the latest.
	Memory float64
	Job    string
	// Image makes a job started now a container job, and Keep keeps its
	// container until "clean".
	Image string
	Keep  bool
	// Wait makes Run wait until a container job's command starts, which may
	// take a download, and fail when it cannot.
	Wait bool
	// Binary is the tentacles command to copy there and to answer ssh's
	// password question; empty means the program that is running.
	Binary string
	// Connected, when set, is called with the way that worked each time a
	// command got an answer.
	Connected func(Connection)

	again   bool // see repeatable
	noCable bool // one just failed
}

// show runs a script there and prints as it goes. With r.again, what a second
// run prints again is left out, so it must print the same from the start.
func (r Client) show(ctx context.Context, script string) error {
	out := &resuming{w: io.Discard}
	if r.Out != nil {
		out.w = r.Out
	}
	return r.over(ctx, func(ctx context.Context, via route) (string, error) {
		out.restart()
		said := &tail{max: 64 << 10}
		c := r.command(ctx, via, script)
		c.Stdout, c.Stderr = out, said
		if r.Err != nil {
			c.Stderr = io.MultiWriter(r.Err, said)
		}
		err := classify(c.Run(), said.String())
		return said.String(), err
	})
}

// relay runs c, prints what it wrote to stderr and reads it too, to tell
// failures apart.
func (r Client) relay(c *exec.Cmd) error {
	errOut := &tail{max: 64 << 10}
	c.Stderr = errOut
	err := c.Run()
	r.print(errOut.String())
	return classify(err, errOut.String())
}

// Control runs on, off or status there.
func (r Client) Control(ctx context.Context, cmd string) error {
	out, err := r.repeatable().forwarded(ctx, tentaclesBin+" "+cmd)
	if r.Out != nil {
		io.WriteString(r.Out, out)
	}
	return err
}

// OnIfClosed is Control "on" for someone who is not there: the daemon of that
// Mac ends maintenance only if its lid is closed. ErrLidOpen means it may be
// open, and that nothing changed.
func (r Client) OnIfClosed(ctx context.Context) error {
	out, err := r.repeatable().forwarded(ctx, tentaclesBin+" on --if-closed")
	if r.Out != nil {
		io.WriteString(r.Out, out)
	}
	var e *Error
	if errors.As(err, &e) && e.code == report.LidOpenExit {
		return failure(ErrLidOpen, e.Detail)
	}
	return err
}

// Mode is a short description of whether that Mac can take jobs now.
func (r Client) Mode(ctx context.Context) string {
	out, _, err := r.repeatable().capture(ctx, tentaclesBin+" status")
	if err != nil {
		return "no answer"
	}
	first, _, _ := strings.Cut(out, "\n")
	return strings.TrimPrefix(first, "mode: ")
}

var unsafeName = regexp.MustCompile(`[^a-z0-9_.-]+`)

// ProjectName turns a folder name into one that is safe in paths and job names.
func ProjectName(dir string) (string, error) {
	name := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(filepath.Base(dir)), "-"), "-._")
	if name == "" {
		return "", fmt.Errorf("folder %q cannot be used as a project name", dir)
	}
	return name, nil
}

// ignoreRules turns .gitignore into rsync filters. Git obeys the last match
// and rsync the first, so the order is reversed. Excluded files are also safe
// from --delete, which keeps what earlier jobs wrote, such as checkpoints.
func ignoreRules(gitignore string) []string {
	var rules []string
	lines := strings.Split(gitignore, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if keep, ok := strings.CutPrefix(l, "!"); ok {
			rules = append(rules, "--filter=+ "+keep)
		} else {
			rules = append(rules, "--filter=- "+l)
		}
	}
	return rules
}

// remoteShell is the ssh that rsync uses. rsync splits it at spaces.
func remoteShell(via route) string {
	words := []string{"ssh"}
	for _, a := range append(via.options(), options()...) {
		if strings.Contains(a, " ") {
			a = "'" + a + "'"
		}
		words = append(words, a)
	}
	return strings.Join(words, " ")
}

// uploadArgs mirrors dir to dest without secrets, git data or ignored files.
func uploadArgs(ctx context.Context, dir, dest string, via route) ([]string, error) {
	args := []string{"-az", "--delete", "-e", remoteShell(via),
		"--exclude=.git", "--exclude=.env*", "--exclude=node_modules"}
	b, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	args = append(args, ignoreRules(string(b))...)
	// Git also knows the .gitignore files in subfolders and the global one.
	git := exec.CommandContext(ctx, "git", "-C", dir, "ls-files", "-z", "-o", "-i", "--exclude-standard", "--directory")
	git.WaitDelay = waitDelay
	out, err := git.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err() // without its answer, ignored files would be copied
	}
	if err == nil {
		for _, f := range strings.Split(string(out), "\x00") {
			if f != "" {
				args = append(args, "--filter=- /"+f)
			}
		}
	}
	return append(args, dir+"/", dest), nil
}

// projectDir refuses folders that hold much more than one project.
func (r Client) projectDir() (string, error) {
	dir := filepath.Clean(r.Dir)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !filepath.IsAbs(dir) {
		return "", fmt.Errorf("the project folder does not exist: %q", r.Dir)
	}
	for _, find := range []func() (string, error){os.UserHomeDir, homedir.Dir} {
		home, err := find()
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(home+"/", strings.TrimSuffix(dir, "/")+"/") {
			return "", errors.New("choose a project folder, not the home folder")
		}
	}
	return dir, nil
}

// job runs one of the commands that manage jobs on that Mac.
func job(cmd string, args ...string) string {
	return strings.TrimSpace(tentaclesBin + " job " + cmd + " " + quoteAll(args))
}

// Jobs lists running and finished jobs.
func (r Client) Jobs(ctx context.Context) error {
	out, err := r.repeatable().forwarded(ctx, job("list"))
	if r.Out != nil {
		io.WriteString(r.Out, out)
	}
	return err
}

// latest is the job that Logs shows without a name, or empty.
func (r Client) latest(ctx context.Context) string {
	got, err := r.Report(ctx)
	if err != nil || len(got.Jobs) == 0 {
		return ""
	}
	for _, j := range got.Jobs {
		if !j.Started.IsZero() {
			return j.Name
		}
	}
	return got.Jobs[0].Name
}

// Logs prints a job's output, or the latest job's when name is empty.
func (r Client) Logs(ctx context.Context, name string, tail int, follow bool) error {
	if name == "" && r.route(ctx).wired() {
		// Named now, so that it is still the same job after a cable is pulled out.
		name = r.latest(ctx)
	}
	args := []string{fmt.Sprintf("--tail=%d", tail), fmt.Sprintf("--follow=%t", follow)}
	if name != "" {
		args = append(args, "--", name)
	}
	// The whole output starts the same every time; its last lines do not.
	r.again = name != "" && tail == 0
	return r.show(ctx, job("logs", args...))
}

const (
	tokenFile = `"$HOME/.config/tentacles/claude-token"`
	// SSH commands get a bare PATH; these are where installers put things.
	setPath = `PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"; `
)

func claudeScript(args []string) string {
	// The login keychain is locked over SSH, so the token comes from a file.
	return setPath +
		`command -v claude >/dev/null && [ -r ` + tokenFile + ` ] || { echo "not set up yet: tentacles extend claude-code, then tentacles claude-login" >&2; exit 1; }; ` +
		`cd && CLAUDE_CODE_OAUTH_TOKEN="$(cat ` + tokenFile + `)" claude -p --output-format json ` + quoteAll(args)
}

// ClaudeLogin stores the token for Claude Code there. It travels through
// stdin so it never shows up in a command line.
func (r Client) ClaudeLogin(ctx context.Context, token string) error {
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return errors.New("invalid token")
	}
	return r.write(ctx, `"$HOME/.config/tentacles"`, tokenFile, token)
}

// write puts content in a private file there, through stdin. dir and path are
// already quoted for the shell.
func (r Client) write(ctx context.Context, dir, path, content string) error {
	return r.feed(ctx, "umask 077; mkdir -p "+dir+" && cat > "+path, content)
}

// feed runs a script there with content as its standard input.
func (r Client) feed(ctx context.Context, script, content string) error {
	args := append(options(), string(r.Host), script)
	c := exec.CommandContext(ctx, "ssh", args...)
	c.Stdin, c.Stdout, c.WaitDelay = strings.NewReader(content), r.Out, waitDelay
	return r.relay(c)
}

// Claude runs Claude Code there without a screen and prints its JSON.
func (r Client) Claude(ctx context.Context, args []string) error {
	return r.show(ctx, claudeScript(args))
}

// Deploy installs the tentacles command as the daemon there.
func (r Client) Deploy(ctx context.Context) error {
	return r.sudo(ctx, "install")
}

// Prepare gives a new Mac its SSH rules and daemon. The key must be let in
// first.
func (r Client) Prepare(ctx context.Context) error {
	return r.sudo(ctx, "prepare")
}

func (r Client) interactive(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, r.Out, r.Err
	return explain(c.Run())
}

// Setup connects to a new Mac and prepares it: SSH key, SSH rules and daemon.
func (r Client) Setup(ctx context.Context) error {
	r.say("1/2 SSH key")
	if !r.reachable(ctx) {
		if err := r.EnsureKey(ctx); err != nil {
			return err
		}
		if err := r.LetIn(ctx); err != nil {
			return err
		}
	}
	r.say("2/2 System (asks for the other Mac's user password)")
	return r.Prepare(ctx)
}

func (r Client) reachable(ctx context.Context) bool {
	return r.command(ctx, route{}, "true").Run() == nil // the way the password then takes
}

const extensionDir = `"$HOME/.tentacles/extensions"`

// extendHead goes to the extension that was copied to name.new.
func extendHead(name string, settings [][2]string) string {
	s := "set -eu; cd " + extensionDir + "; " + setPath
	for _, kv := range settings {
		s += "export " + kv[0] + "=" + Quote(kv[1]) + "; "
	}
	return s + ". ./" + name + ".new; "
}

// extendTail runs install between before and the check that it worked, unless
// the extension already works, and keeps it for Check only once it does.
func extendTail(name, already, before, install string) string {
	return "if check; then " + already + "echo 'already working'; else " + before + install + "; check || { echo 'installed, but its check fails' >&2; exit 1; }; echo 'installed'; fi; " +
		"mv " + name + ".new " + name + ".sh"
}

func extendScript(name string, settings [][2]string) string {
	return extendHead(name, settings) + extendTail(name, "", "", "install")
}

var extensionName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Extend installs an extension there, printing what it says to Out as it
// goes. The script may use sudo.
func (r Client) Extend(ctx context.Context, name, script string, settings [][2]string) error {
	if !extensionName.MatchString(name) {
		return fmt.Errorf("invalid extension name: %q", name)
	}
	if _, err := r.forwarded(ctx, job("allowed")); err != nil {
		return err
	}
	if err := r.write(ctx, extensionDir, `"$HOME/.tentacles/extensions/`+name+`.new"`, script); err != nil {
		return err
	}
	if r.Password != nil {
		return r.extendWithPassword(ctx, name, settings)
	}
	args := append(isolation(), "-t", string(r.Host), "/bin/sh -c "+Quote(extendScript(name, settings)))
	return r.interactive(ctx, "ssh", args...)
}

const (
	checkHead = "cd " + extensionDir + ` 2>/dev/null || exit 0; ` + setPath + `bad=0
`
	// out is where a check prints: nowhere for the command line. The app keeps
	// it in a file, since a pipe would wait for what a check leaves running.
	quietChecks  = "out=/dev/null\nfor f in "
	loggedChecks = "out=.check.$$\nfor f in "
	checkTail    = `; do
	[ -e "$f" ] || continue
	if (. "./$f"; check) >"$out" 2>&1; then echo "ok      ${f%.sh}"; else
		echo "FAILED  ${f%.sh}"; bad=1
		[ "$out" = /dev/null ] || tail -c 4000 "$out" | tail -n 20 | LC_ALL=C sed 's/^/| /'
	fi
done
[ "$out" = /dev/null ] || rm -f "${out:?}"
exit $bad`
	checkScript = checkHead + quietChecks + "*.sh" + checkTail
)

// Check runs the check of every extension installed there.
func (r Client) Check(ctx context.Context) error {
	return r.show(ctx, "/bin/sh -c "+Quote(checkScript))
}
