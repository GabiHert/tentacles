// Package remote runs jobs on a borrowed Mac over SSH.
package remote

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// SSH sessions do not load the shell profile, so paths are absolute.
const (
	tentaclesBin = "/usr/local/bin/tentacles"
	dockerBin    = "/Applications/OrbStack.app/Contents/MacOS/xbin/docker"
	orbBin       = "/opt/homebrew/bin/orb"
	claudeBin    = "/opt/homebrew/bin/claude"
	projects     = "/Volumes/Jobs/projetos"
	jobFilter    = "--filter label=tentacles.job"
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

func (h Host) ssh(script string) *exec.Cmd {
	args := append([]string{"-n"}, sshOptions...)
	c := exec.Command("ssh", append(args, string(h), script)...)
	c.Stderr = os.Stderr
	return c
}

func (h Host) show(script string) error {
	c := h.ssh(script)
	c.Stdout = os.Stdout
	return explain(c.Run())
}

func (h Host) read(script string) (string, error) {
	out, err := h.ssh(script).Output()
	return strings.TrimSpace(string(out)), explain(err)
}

func explain(err error) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	if exit.ExitCode() == 255 {
		return errors.New("a conexão falhou ou caiu: o Mac pode estar dormindo ou fora da rede")
	}
	return fmt.Errorf("o comando falhou no outro Mac (código %d)", exit.ExitCode())
}

// Control runs on, off or status there.
func (h Host) Control(cmd string) error { return h.show(tentaclesBin + " " + cmd) }

// Mode is a short description of whether that Mac can take jobs now.
func (h Host) Mode() string {
	c := h.ssh(tentaclesBin + " status")
	c.Stderr = nil
	out, err := c.Output()
	if err != nil {
		return "sem resposta"
	}
	first, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimPrefix(first, "modo: ")
}

var unsafeName = regexp.MustCompile(`[^a-z0-9_.-]+`)

// ProjectName turns a folder name into one valid as a container name.
func ProjectName(dir string) (string, error) {
	name := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(filepath.Base(dir)), "-"), "-._")
	if name == "" {
		return "", fmt.Errorf("a pasta %q não serve como nome de projeto", dir)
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

func startScript(project, job, image string, cmd []string) string {
	dir := projects + "/" + project
	return fmt.Sprintf("%s run -d --name %s --label tentacles.job=%s -v %s:/app -w /app %s %s",
		dockerBin, job, project, dir, Quote(image), quoteAll(cmd))
}

// Run copies the current folder and starts cmd there in a container.
func (h Host) Run(image string, cmd []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if home, _ := os.UserHomeDir(); dir == home || dir == "/" {
		return errors.New("entre na pasta de um projeto antes")
	}
	project, err := ProjectName(dir)
	if err != nil {
		return err
	}
	status, err := h.read(tentaclesBin + " status")
	if err != nil {
		return err
	}
	if strings.Contains(status, "modo: parado") {
		return errors.New("o Mac está em modo parado: feche a tampa e ligue o carregador")
	}
	running, err := h.read(fmt.Sprintf("mount | grep -q ' on /Volumes/Jobs ' || { echo 'o volume Jobs não está montado' >&2; exit 1; }; "+
		"mkdir -p %s/%s && %s start >/dev/null 2>&1; %s ps %s --format '{{.Names}}'",
		projects, project, orbBin, dockerBin, jobFilter))
	if err != nil {
		return err
	}
	if running != "" {
		return fmt.Errorf("já há um job rodando: %s", running)
	}
	args, err := uploadArgs(dir, string(h)+":"+projects+"/"+project+"/")
	if err != nil {
		return err
	}
	up := exec.Command("rsync", args...)
	up.Stderr = os.Stderr
	if err := up.Run(); err != nil {
		return fmt.Errorf("a cópia do projeto falhou: %w", err)
	}
	job := project + "-" + time.Now().Format("0102-150405")
	if _, err := h.read(startScript(project, job, image, cmd)); err != nil {
		return err
	}
	fmt.Println(job)
	return nil
}

// Jobs lists running and finished jobs.
func (h Host) Jobs() error {
	return h.show(fmt.Sprintf("%s ps -a %s --format 'table {{.Names}}\t{{.Status}}\t{{.Image}}\t{{.Command}}'", dockerBin, jobFilter))
}

var validJob = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// Logs prints a job's output, or the latest job's when job is empty.
func (h Host) Logs(job string, follow bool) error {
	if job == "" {
		var err error
		job, err = h.read(fmt.Sprintf("%s ps -a -n 1 %s --format '{{.Names}}'", dockerBin, jobFilter))
		if err != nil {
			return err
		}
		if job == "" {
			return errors.New("nenhum job ainda")
		}
	}
	if !validJob.MatchString(job) {
		return errors.New("nome de job inválido")
	}
	f := ""
	if follow {
		f = "-f "
	}
	return h.show(dockerBin + " logs " + f + job)
}

// Cancel kills a job and keeps its output.
func (h Host) Cancel(job string) error {
	if !validJob.MatchString(job) {
		return errors.New("nome de job inválido")
	}
	return h.show(dockerBin + " kill " + job)
}

// Pull brings a file or folder a job produced back to the same place here.
func (h Host) Pull(path string) error {
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return errors.New("use um caminho dentro do projeto, como dist/ ou modelo.pt")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	project, err := ProjectName(dir)
	if err != nil {
		return err
	}
	path = filepath.Clean(path)
	if strings.ContainsAny(path, " '\"\\$`*?[]()&;|<>\n") {
		return errors.New("o caminho tem caracteres que a cópia não aceita")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	c := exec.Command("rsync", "-az", "-e", "ssh "+strings.Join(sshOptions, " "),
		string(h)+":"+projects+"/"+project+"/"+path, filepath.Dir(path)+"/")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

// Clean frees disk: finished jobs with their output, and unused images.
func (h Host) Clean() error {
	return h.show(fmt.Sprintf("%s container prune -f %s && %s image prune -af", dockerBin, jobFilter, dockerBin))
}

func claudeScript(args []string) string {
	// The login keychain is locked over SSH, so the token comes from a file.
	return `t="$HOME/.config/tentacles/claude-token"; ` +
		`[ -r "$t" ] || { echo "falta o token do Claude em $t" >&2; exit 1; }; ` +
		`cd && CLAUDE_CODE_OAUTH_TOKEN="$(cat "$t")" ` +
		claudeBin + " -p --output-format json " + quoteAll(args)
}

// Claude runs Claude Code there without a screen and prints its JSON.
func (h Host) Claude(args []string) error { return h.show(claudeScript(args)) }

// Deploy installs this same binary as the daemon there. sudo asks for the
// password in this terminal.
func (h Host) Deploy() error {
	user, _, ok := strings.Cut(string(h), "@")
	if !ok {
		return errors.New("o endereço precisa ser usuario@mac")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	const staged = ".cache/tentacles-novo"
	if _, err := h.read("mkdir -p .cache"); err != nil {
		return err
	}
	cp := exec.Command("scp", append(append([]string{"-q"}, sshOptions...), self, string(h)+":"+staged)...)
	cp.Stderr = os.Stderr
	if err := cp.Run(); err != nil {
		return fmt.Errorf("a cópia do binário falhou: %w", err)
	}
	c := exec.Command("ssh", "-t", string(h), "sudo ./"+staged+" install --user "+Quote(user))
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return explain(c.Run())
}
