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

var sshOptions = []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=15"}

// Client runs commands on one borrowed Mac.
type Client struct {
	Host Host
	Dir  string // local project folder
	Out  io.Writer
	Err  io.Writer
}

func (r Client) ssh(ctx context.Context, script string) *exec.Cmd {
	args := append([]string{"-n"}, sshOptions...)
	c := exec.CommandContext(ctx, "ssh", append(args, string(r.Host), script)...)
	c.Stderr = r.Err
	return c
}

func (r Client) show(ctx context.Context, script string) error {
	c := r.ssh(ctx, script)
	c.Stdout = r.Out
	return explain(c.Run())
}

func (r Client) read(ctx context.Context, script string) (string, error) {
	out, err := r.ssh(ctx, script).Output()
	return strings.TrimSpace(string(out)), explain(err)
}

func explain(err error) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	if exit.ExitCode() == 255 {
		return errors.New("the connection failed or dropped: the Mac may be asleep or off the network")
	}
	return fmt.Errorf("the command failed on the other Mac (exit code %d)", exit.ExitCode())
}

// Control runs on, off or status there.
func (r Client) Control(ctx context.Context, cmd string) error {
	return r.show(ctx, tentaclesBin+" "+cmd)
}

// Mode is a short description of whether that Mac can take jobs now.
func (r Client) Mode(ctx context.Context) string {
	c := r.ssh(ctx, tentaclesBin+" status")
	c.Stderr = nil
	out, err := c.Output()
	if err != nil {
		return "no answer"
	}
	first, _, _ := strings.Cut(string(out), "\n")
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

// uploadArgs mirrors dir to dest without secrets, git data or ignored files.
func uploadArgs(dir, dest string) ([]string, error) {
	args := []string{"-az", "--delete", "-e", "ssh " + strings.Join(sshOptions, " "),
		"--exclude=.git", "--exclude=.env*", "--exclude=node_modules"}
	b, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	args = append(args, ignoreRules(string(b))...)
	// Git also knows the .gitignore files in subfolders and the global one.
	git := exec.Command("git", "-C", dir, "ls-files", "-z", "-o", "-i", "--exclude-standard", "--directory")
	if out, err := git.Output(); err == nil {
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
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(home+"/", strings.TrimSuffix(dir, "/")+"/") {
		return "", errors.New("choose a project folder, not the home folder")
	}
	return dir, nil
}

// job runs one of the commands that manage jobs on that Mac.
func job(cmd string, args ...string) string {
	return strings.TrimSpace(tentaclesBin + " job " + cmd + " " + quoteAll(args))
}

// Run copies the project folder and starts cmd there.
func (r Client) Run(ctx context.Context, cmd []string) error {
	dir, err := r.projectDir()
	if err != nil {
		return err
	}
	project, err := ProjectName(dir)
	if err != nil {
		return err
	}
	if _, err := r.read(ctx, job("ready", project)); err != nil {
		return err
	}
	args, err := uploadArgs(dir, string(r.Host)+":"+home+"/projects/"+project+"/")
	if err != nil {
		return err
	}
	up := exec.CommandContext(ctx, "rsync", args...)
	up.Stderr = r.Err
	if err := up.Run(); err != nil {
		return fmt.Errorf("copying the project failed: %w", err)
	}
	return r.show(ctx, job("start", append([]string{project}, cmd...)...))
}

// Jobs lists running and finished jobs.
func (r Client) Jobs(ctx context.Context) error { return r.show(ctx, job("list")) }

// Logs prints a job's output, or the latest job's when name is empty.
func (r Client) Logs(ctx context.Context, name string, tail int, follow bool) error {
	args := []string{fmt.Sprintf("--tail=%d", tail), fmt.Sprintf("--follow=%t", follow)}
	if name != "" {
		args = append(args, "--", name)
	}
	return r.show(ctx, job("logs", args...))
}

// Cancel stops a job and keeps its output.
func (r Client) Cancel(ctx context.Context, name string) error {
	return r.show(ctx, job("cancel", name))
}

// Clean deletes finished jobs and, if asked, the project copies.
func (r Client) Clean(ctx context.Context, projects bool) error {
	return r.show(ctx, job("clean", fmt.Sprintf("--projects=%t", projects)))
}

// Pull brings a file or folder a job produced back to the same place here.
func (r Client) Pull(ctx context.Context, path string) error {
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return errors.New("use a path inside the project, such as dist/ or model.pt")
	}
	dir, err := r.projectDir()
	if err != nil {
		return err
	}
	project, err := ProjectName(dir)
	if err != nil {
		return err
	}
	path = filepath.Clean(path)
	if strings.ContainsAny(path, " '\"\\$`*?[]()&;|<>\n") {
		return errors.New("the path has characters the copy does not accept")
	}
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o755); err != nil {
		return err
	}
	c := exec.CommandContext(ctx, "rsync", "-az", "-e", "ssh "+strings.Join(sshOptions, " "),
		string(r.Host)+":"+home+"/projects/"+project+"/"+path, filepath.Join(dir, filepath.Dir(path))+"/")
	c.Stdout, c.Stderr = r.Out, r.Err
	return c.Run()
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
	args := append(append([]string{}, sshOptions...), string(r.Host),
		"umask 077; mkdir -p "+dir+" && cat > "+path)
	c := exec.CommandContext(ctx, "ssh", args...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(content), r.Out, r.Err
	return explain(c.Run())
}

// Claude runs Claude Code there without a screen and prints its JSON.
func (r Client) Claude(ctx context.Context, args []string) error {
	return r.show(ctx, claudeScript(args))
}

// Deploy installs this same binary as the daemon there. sudo asks for the
// password in this terminal.
func (r Client) Deploy(ctx context.Context) error {
	return r.sudo(ctx, "install")
}

// sudo copies this binary there and runs one of its commands as root.
func (r Client) sudo(ctx context.Context, cmd string) error {
	user, _, ok := strings.Cut(string(r.Host), "@")
	if !ok {
		return errors.New("the address must be user@mac")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	const staged = ".cache/tentacles-new"
	// Maintenance keeps an older daemon from killing the installation. The
	// new one starts in maintenance too.
	if _, err := r.read(ctx, "mkdir -p .cache; [ ! -S /var/run/tentacles.sock ] || "+tentaclesBin+" off"); err != nil {
		return err
	}
	cp := exec.CommandContext(ctx, "scp", append(append([]string{"-q"}, sshOptions...), self, string(r.Host)+":"+staged)...)
	cp.Stderr = r.Err
	if err := cp.Run(); err != nil {
		return fmt.Errorf("copying the binary failed: %w", err)
	}
	return r.interactive(ctx, "ssh", "-t", string(r.Host), "sudo ./"+staged+" "+cmd+" --user "+Quote(user))
}

func (r Client) interactive(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, r.Out, r.Err
	return explain(c.Run())
}

// Setup connects to a new Mac and prepares it: SSH key, SSH rules and daemon.
func (r Client) Setup(ctx context.Context) error {
	fmt.Fprintln(r.Out, "1/2 SSH key")
	if err := r.ensureKey(ctx); err != nil {
		return err
	}
	fmt.Fprintln(r.Out, "2/2 System (asks for the other Mac's user password)")
	return r.sudo(ctx, "prepare")
}

func (r Client) reachable(ctx context.Context) bool {
	c := r.ssh(ctx, "true")
	c.Stderr = nil
	return c.Run() == nil
}

func (r Client) ensureKey(ctx context.Context) error {
	if r.reachable(ctx) {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	key := filepath.Join(home, ".ssh", "id_ed25519")
	if _, err := os.Stat(key); errors.Is(err, os.ErrNotExist) {
		if err := r.interactive(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key); err != nil {
			return err
		}
	}
	if err := r.interactive(ctx, "ssh-copy-id", "-i", key+".pub", string(r.Host)); err != nil {
		return errors.New("could not log in: check that Remote Login is on and that the user and password are right")
	}
	if !r.reachable(ctx) {
		return fmt.Errorf("the key was copied but does not log in on its own; if %s has a passphrase, run: ssh-add --apple-use-keychain %s", key, key)
	}
	return nil
}

const extensionDir = `"$HOME/.tentacles/extensions"`

// extendScript installs an extension that was copied to name.new, unless it
// already works, and keeps it for Check only once it does.
func extendScript(name string, settings [][2]string) string {
	s := "set -eu; cd " + extensionDir + "; " + setPath
	for _, kv := range settings {
		s += "export " + kv[0] + "=" + Quote(kv[1]) + "; "
	}
	return s + ". ./" + name + ".new; " +
		"if check; then echo 'already working'; else install; check || { echo 'installed, but its check fails' >&2; exit 1; }; echo 'installed'; fi; " +
		"mv " + name + ".new " + name + ".sh"
}

// Extend installs an extension there. It has a terminal, so the script can
// use sudo.
func (r Client) Extend(ctx context.Context, name, script string, settings [][2]string) error {
	if _, err := r.read(ctx, job("allowed")); err != nil {
		return err
	}
	if err := r.write(ctx, extensionDir, `"$HOME/.tentacles/extensions/`+name+`.new"`, script); err != nil {
		return err
	}
	return r.interactive(ctx, "ssh", "-t", string(r.Host), "/bin/sh -c "+Quote(extendScript(name, settings)))
}

const checkScript = "cd " + extensionDir + ` 2>/dev/null || exit 0; ` + setPath + `bad=0
for f in *.sh; do
	[ -e "$f" ] || continue
	if (. "./$f"; check) >/dev/null 2>&1; then echo "ok      ${f%.sh}"; else echo "FAILED  ${f%.sh}"; bad=1; fi
done
exit $bad`

// Check runs the check of every extension installed there.
func (r Client) Check(ctx context.Context) error {
	return r.show(ctx, "/bin/sh -c "+Quote(checkScript))
}
