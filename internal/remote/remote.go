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
)

// SSH sessions do not load the shell profile, so paths are absolute.
const (
	tentaclesBin = "/usr/local/bin/tentacles"
	dockerBin    = "/Applications/OrbStack.app/Contents/MacOS/xbin/docker"
	orbBin       = "/Applications/OrbStack.app/Contents/MacOS/bin/orb"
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
		return errors.New("a conexão falhou ou caiu: o Mac pode estar dormindo ou fora da rede")
	}
	return fmt.Errorf("o comando falhou no outro Mac (código %d)", exit.ExitCode())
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

// projectDir refuses folders that hold much more than one project.
func (r Client) projectDir() (string, error) {
	dir := filepath.Clean(r.Dir)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !filepath.IsAbs(dir) {
		return "", fmt.Errorf("a pasta do projeto não existe: %q", r.Dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(home+"/", strings.TrimSuffix(dir, "/")+"/") {
		return "", errors.New("escolha a pasta de um projeto, não a pasta do usuário")
	}
	return dir, nil
}

// Run copies the project folder and starts cmd there in a container.
func (r Client) Run(ctx context.Context, image string, cmd []string) error {
	dir, err := r.projectDir()
	if err != nil {
		return err
	}
	project, err := ProjectName(dir)
	if err != nil {
		return err
	}
	status, err := r.read(ctx, tentaclesBin+" status")
	if err != nil {
		return err
	}
	if strings.Contains(status, "modo: parado") {
		return errors.New("o Mac está em modo parado: feche a tampa e ligue o carregador")
	}
	running, err := r.read(ctx, fmt.Sprintf("mount | grep -q ' on /Volumes/Jobs ' || { echo 'o volume Jobs não está montado' >&2; exit 1; }; "+
		"mkdir -p %s/%s && %s start >/dev/null 2>&1; %s ps %s --format '{{.Names}}'",
		projects, project, orbBin, dockerBin, jobFilter))
	if err != nil {
		return err
	}
	if running != "" {
		return fmt.Errorf("já há um job rodando: %s", running)
	}
	args, err := uploadArgs(dir, string(r.Host)+":"+projects+"/"+project+"/")
	if err != nil {
		return err
	}
	up := exec.CommandContext(ctx, "rsync", args...)
	up.Stderr = r.Err
	if err := up.Run(); err != nil {
		return fmt.Errorf("a cópia do projeto falhou: %w", err)
	}
	job := project + "-" + time.Now().Format("0102-150405")
	if _, err := r.read(ctx, startScript(project, job, image, cmd)); err != nil {
		return err
	}
	_, err = fmt.Fprintln(r.Out, job)
	return err
}

// Jobs lists running and finished jobs.
func (r Client) Jobs(ctx context.Context) error {
	return r.show(ctx, fmt.Sprintf("%s ps -a %s --format 'table {{.Names}}\t{{.Status}}\t{{.Image}}\t{{.Command}}'", dockerBin, jobFilter))
}

var validJob = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// Logs prints a job's output, or the latest job's when job is empty.
func (r Client) Logs(ctx context.Context, job string, tail int, follow bool) error {
	if job == "" {
		var err error
		job, err = r.read(ctx, fmt.Sprintf("%s ps -a -n 1 %s --format '{{.Names}}'", dockerBin, jobFilter))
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
	if tail > 0 {
		f += fmt.Sprintf("--tail %d ", tail)
	}
	return r.show(ctx, dockerBin+" logs "+f+job)
}

// Cancel kills a job and keeps its output.
func (r Client) Cancel(ctx context.Context, job string) error {
	if !validJob.MatchString(job) {
		return errors.New("nome de job inválido")
	}
	return r.show(ctx, dockerBin+" kill "+job)
}

// Pull brings a file or folder a job produced back to the same place here.
func (r Client) Pull(ctx context.Context, path string) error {
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return errors.New("use um caminho dentro do projeto, como dist/ ou modelo.pt")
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
		return errors.New("o caminho tem caracteres que a cópia não aceita")
	}
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o755); err != nil {
		return err
	}
	c := exec.CommandContext(ctx, "rsync", "-az", "-e", "ssh "+strings.Join(sshOptions, " "),
		string(r.Host)+":"+projects+"/"+project+"/"+path, filepath.Join(dir, filepath.Dir(path))+"/")
	c.Stdout, c.Stderr = r.Out, r.Err
	return c.Run()
}

// Clean frees disk: finished jobs with their output, and unused images.
func (r Client) Clean(ctx context.Context) error {
	return r.show(ctx, fmt.Sprintf("%s container prune -f %s && %s image prune -af", dockerBin, jobFilter, dockerBin))
}

const (
	tokenFile = `"$HOME/.config/tentacles/claude-token"`
	// The official installer and Homebrew use different places.
	findClaude = `c="$HOME/.local/bin/claude"; [ -x "$c" ] || c=/opt/homebrew/bin/claude; `
)

func claudeScript(args []string) string {
	// The login keychain is locked over SSH, so the token comes from a file.
	return findClaude +
		`[ -x "$c" ] && [ -r ` + tokenFile + ` ] || { echo "falta configurar: tentacles claude-login" >&2; exit 1; }; ` +
		`cd && CLAUDE_CODE_OAUTH_TOKEN="$(cat ` + tokenFile + `)" "$c" -p --output-format json ` + quoteAll(args)
}

// ClaudeLogin installs Claude Code there if needed and stores the token,
// which travels through stdin so it never shows up in a command line.
func (r Client) ClaudeLogin(ctx context.Context, token string) error {
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return errors.New("token inválido")
	}
	if err := r.show(ctx, findClaude+`[ -x "$c" ] || curl -fsSL https://claude.ai/install.sh | bash`); err != nil {
		return err
	}
	args := append(append([]string{}, sshOptions...), string(r.Host),
		`umask 077; mkdir -p "$HOME/.config/tentacles" && cat > `+tokenFile)
	c := exec.CommandContext(ctx, "ssh", args...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(token), r.Out, r.Err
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
		return errors.New("o endereço precisa ser usuario@mac")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	const staged = ".cache/tentacles-novo"
	// Maintenance keeps an older daemon from killing the installation. The
	// new one starts in maintenance too.
	if _, err := r.read(ctx, "mkdir -p .cache; [ ! -S /var/run/tentacles.sock ] || "+tentaclesBin+" off"); err != nil {
		return err
	}
	cp := exec.CommandContext(ctx, "scp", append(append([]string{"-q"}, sshOptions...), self, string(r.Host)+":"+staged)...)
	cp.Stderr = r.Err
	if err := cp.Run(); err != nil {
		return fmt.Errorf("a cópia do binário falhou: %w", err)
	}
	return r.interactive(ctx, "ssh", "-t", string(r.Host), "sudo ./"+staged+" "+cmd+" --user "+Quote(user))
}

func (r Client) interactive(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, r.Out, r.Err
	return explain(c.Run())
}

// Setup prepares a new Mac from here: SSH key, system and OrbStack.
func (r Client) Setup(ctx context.Context, diskGB, memoryGB int) error {
	if memoryGB < 1 {
		return errors.New("a memória precisa ser de pelo menos 1 GB")
	}
	fmt.Fprintln(r.Out, "1/3 Chave SSH")
	if err := r.ensureKey(ctx); err != nil {
		return err
	}
	fmt.Fprintln(r.Out, "2/3 Sistema (pede a senha do usuário do outro Mac)")
	if err := r.sudo(ctx, fmt.Sprintf("prepare --disk %d", diskGB)); err != nil {
		return err
	}
	fmt.Fprintln(r.Out, "3/3 Containers")
	return r.show(ctx, orbScript(memoryGB))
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
		return errors.New("não consegui entrar: confira se o Login Remoto está ligado e se o usuário e a senha estão certos")
	}
	if !r.reachable(ctx) {
		return fmt.Errorf("a chave foi copiada, mas não entra sozinha; se %s tem senha, rode: ssh-add --apple-use-keychain %s", key, key)
	}
	return nil
}

// orbScript points a new OrbStack at the limited volume before its first
// start, and leaves an existing configuration alone.
func orbScript(memoryGB int) string {
	config := fmt.Sprintf(`{"data_dir": "/Volumes/Jobs/orbstack", "memory_mib": %d, "docker.expose_ports_to_lan": false, "machines.expose_ports_to_lan": false, "setup.use_admin": false}`, memoryGB*1024)
	return `set -e; umask 077; mkdir -p "$HOME/.orbstack" /Volumes/Jobs/projetos /Volumes/Jobs/orbstack; ` +
		`f="$HOME/.orbstack/vmconfig.json"; [ -e "$f" ] || printf '%s\n' ` + Quote(config) + ` > "$f"; ` +
		orbBin + ` start >/dev/null; ` +
		`grep -q '"/Volumes/Jobs/' "$f" || echo 'aviso: o OrbStack já existia e guarda os dados fora do volume Jobs, sem limite de disco' >&2; ` +
		dockerBin + ` run --rm hello-world >/dev/null && echo 'um container rodou'`
}
