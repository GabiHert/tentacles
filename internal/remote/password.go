package remote

// Passwords never go in an argument, an environment variable or a file. ssh
// gets it through a private socket, and sudo on the other Mac through the
// encrypted standard input.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	homedir "tentacles/internal/home"
)

// password returns a password that the caller zeroes after use.
func (r Client) password() ([]byte, error) {
	p, err := r.Password()
	if err != nil {
		return nil, err
	}
	// One line is what ssh and sudo read, so anything else cannot be right.
	if len(p) == 0 || bytes.ContainsAny(p, "\r\n\x00") {
		clear(p)
		return nil, failure(ErrPassword, "")
	}
	return p, nil
}

func (r Client) binary() (string, error) {
	if r.Binary != "" {
		return r.Binary, nil
	}
	return os.Executable()
}

// --- ssh asks for a password by running a program: ours, which asks us.

type askpass struct {
	dir, socket string
	listener    net.Listener
	done        sync.WaitGroup

	// Read after close only.
	answered, refused bool
	err               error
}

func (r Client) askpass() (*askpass, error) {
	// /tmp, because the path of a socket has to be short.
	dir, err := os.MkdirTemp("/tmp", "tentacles-") // made 0700
	if err != nil {
		return nil, err
	}
	a := &askpass{dir: dir, socket: filepath.Join(dir, "s")}
	if a.listener, err = net.Listen("unix", a.socket); err == nil {
		err = os.Chmod(a.socket, 0o600)
	}
	if err != nil {
		a.close()
		return nil, err
	}
	a.done.Go(func() {
		for {
			c, err := a.listener.Accept()
			if err != nil {
				return
			}
			a.answer(c, r)
		}
	})
	return a, nil
}

// answer gives the password once. Being asked again means it was wrong.
func (a *askpass) answer(c net.Conn, r Client) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	prompt, err := bufio.NewReader(io.LimitReader(c, 4096)).ReadString('\n')
	// ssh also asks about unknown hosts and key passphrases this way.
	if err != nil || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(prompt)), "password:") {
		return
	}
	if a.answered {
		a.refused = true
		return
	}
	p, err := r.password()
	if err != nil {
		a.err = err
		return
	}
	defer clear(p)
	a.answered = true
	c.Write(p)
}

func (a *askpass) close() {
	if a.listener != nil {
		a.listener.Close()
	}
	a.done.Wait()
	os.RemoveAll(a.dir) // the folder made above
}

// AskPass is the program ssh runs: it prints the answer to prompt, taken from
// the socket named by TENTACLES_ASKPASS.
func AskPass(socket, prompt string, out io.Writer) error {
	c, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := fmt.Fprintln(c, strings.NewReplacer("\n", " ", "\r", " ").Replace(prompt)); err != nil {
		return err
	}
	p, err := io.ReadAll(c)
	defer clear(p)
	if err != nil {
		return err
	}
	if len(p) == 0 {
		return errors.New("no answer to give")
	}
	if _, err := out.Write(p); err != nil {
		return err
	}
	_, err = io.WriteString(out, "\n")
	return err
}

// --- The key.

// EnsureKey makes this Mac's SSH key, if it has none.
func (r Client) EnsureKey(ctx context.Context) error {
	dir, err := sshDir()
	if err != nil {
		return err
	}
	key := filepath.Join(dir, "id_ed25519")
	if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput()
	if err != nil {
		return fmt.Errorf("could not make an SSH key: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// LetIn adds this Mac's key to the other one, which takes the password there.
// With Password set, the host key must be trusted already.
func (r Client) LetIn(ctx context.Context) error {
	if r.reachable(ctx) {
		return nil
	}
	dir, err := sshDir()
	if err != nil {
		return err
	}
	key := filepath.Join(dir, "id_ed25519")
	// ssh-copy-id takes -i for the key to copy, so ssh's own -i stays out.
	args := []string{"-i", key + ".pub"}
	if iso := isolation(); iso != nil {
		args = append(args, iso[:len(iso)-2]...) // all but -i and its key
	}
	if r.Password == nil {
		c := r.copyID(ctx, append(args, string(r.Host)))
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, r.Out, r.Err
		if err := c.Run(); err != nil {
			return errors.New("could not log in: check that Remote Login is on and that the user and password are right")
		}
	} else if err := r.copyIDWithPassword(ctx, args); err != nil {
		return err
	}
	if !r.reachable(ctx) {
		return fmt.Errorf("the key was copied but does not log in on its own; if %s has a passphrase, run: ssh-add --apple-use-keychain %s", key, key)
	}
	return nil
}

func (r Client) copyID(ctx context.Context, args []string) *exec.Cmd {
	c := exec.CommandContext(ctx, "ssh-copy-id", args...)
	// It works in ~/.ssh.
	if dir, err := homedir.Dir(); err == nil && os.Getenv("TENTACLES_HOME") != "" {
		c.Env = append(os.Environ(), "HOME="+dir)
	}
	return c
}

func (r Client) copyIDWithPassword(ctx context.Context, args []string) error {
	bin, err := r.binary()
	if err != nil {
		return err
	}
	a, err := r.askpass()
	if err != nil {
		return err
	}
	c := r.copyID(ctx, append(args, "-o", "ConnectTimeout=5", "-o", "NumberOfPasswordPrompts=1",
		"-o", "StrictHostKeyChecking=yes", string(r.Host)))
	if c.Env == nil {
		c.Env = os.Environ()
	}
	c.Env = append(c.Env, "SSH_ASKPASS="+bin, "SSH_ASKPASS_REQUIRE=force", "TENTACLES_ASKPASS="+a.socket)
	errOut := &tail{max: 64 << 10}
	c.Stderr = errOut
	c.WaitDelay = waitDelay
	err = c.Run()
	a.close()
	stderr := errOut.String()
	switch {
	case err == nil:
		return nil
	case a.err != nil:
		return a.err
	case a.refused || a.answered && strings.Contains(stderr, "Permission denied"):
		return failure(ErrPassword, lastLine(stderr))
	case keyChanged(stderr):
		return failure(ErrKeyChanged, lastLine(stderr))
	// It answered, and turned the key down without offering to take a password.
	case !a.answered && strings.Contains(stderr, "Permission denied (publickey)"):
		return failure(ErrKeyOnly, lastLine(stderr))
	case noConnection(stderr):
		return failure(ErrNoAnswer, lastLine(stderr))
	}
	return &Error{Detail: lastLine(stderr), text: "could not log in: check that Remote Login is on and that the user may use it"}
}

// --- sudo on the other Mac.

const staged = ".cache/tentacles-new"

// sudo copies the tentacles command there and runs one of its commands as root.
func (r Client) sudo(ctx context.Context, cmd string) error {
	user, _, ok := strings.Cut(string(r.Host), "@")
	if !ok {
		return errors.New("the address must be user@mac")
	}
	bin, err := r.binary()
	if err != nil {
		return err
	}
	// Maintenance keeps an older daemon from killing the installation. The
	// new one starts in maintenance too.
	if _, err := r.forwarded(ctx, "mkdir -p .cache; [ ! -S /var/run/tentacles.sock ] || "+tentaclesBin+" off"); err != nil {
		return err
	}
	// Only the program may take a cable. The password goes the usual way.
	var said string
	err = r.repeatable().over(ctx, func(ctx context.Context, via route) (string, error) {
		errOut := &tail{max: 64 << 10}
		args := append(append([]string{"-q"}, via.options()...), options()...)
		cp := exec.CommandContext(ctx, "scp", append(args, bin, string(r.Host)+":"+staged)...)
		cp.Stderr, cp.WaitDelay = errOut, waitDelay
		err := copyError(cp.Run(), errOut.String())
		said = errOut.String()
		return said, err
	})
	r.print(said)
	if err != nil {
		return fmt.Errorf("copying the binary failed: %w", err)
	}
	command := "./" + staged + " " + cmd + " --user " + Quote(user)
	if r.Password == nil {
		return r.interactive(ctx, "ssh", append(isolation(), "-t", string(r.Host), "sudo "+command)...)
	}
	return r.sudoOnce(ctx, command)
}

// shared lets two streams write to the same place.
type shared struct {
	mu   *sync.Mutex
	w    io.Writer
	keep *tail
}

func (s shared) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep.Write(p)
	if s.w != nil {
		s.w.Write(p)
	}
	return len(p), nil
}

func wrongPassword(output string) bool {
	return has(output, "Sorry, try again", "incorrect password attempt", "no password was provided")
}

func notAdmin(output string) bool {
	return has(output, "is not in the sudoers file", "may not run sudo", "is not allowed to execute")
}

// sudoOnce runs one command as root, with the password on its standard input
// and no terminal, so nothing can echo it. A wrong one is not tried again:
// sudo finds the input closed.
func (r Client) sudoOnce(ctx context.Context, command string) error {
	p, err := r.password()
	if err != nil {
		return err
	}
	in := append(append(make([]byte, 0, len(p)+1), p...), '\n')
	clear(p)
	defer clear(in)
	started, err := mark()
	if err != nil {
		return err
	}
	// One sudo, which says so before the command: a second one might ask
	// again. The command reads nothing, so that it can never get the password
	// when sudo did not want it.
	script := "export LC_ALL=C; sudo -k; sudo -S -p '' /bin/sh -c " +
		Quote("echo "+started+`; exec "$0" "$@" </dev/null`) + " " + command
	var mu sync.Mutex
	stdout, stderr := &tail{max: 64 << 10}, &tail{max: 64 << 10}
	c := exec.CommandContext(ctx, "ssh", append(options(), string(r.Host), script)...)
	c.Stdin = bytes.NewReader(in)
	out := &opening{w: shared{&mu, r.Out, stdout}, mark: started, found: r.accepted}
	c.Stdout, c.Stderr = out, shared{&mu, r.Err, stderr}
	c.WaitDelay = waitDelay
	err = c.Run()
	out.flush()
	if err == nil {
		return nil
	}
	said := stderr.String()
	switch {
	case notAdmin(said):
		return failure(ErrNotAdmin, lastLine(said))
	case wrongPassword(said):
		return failure(ErrPassword, lastLine(said))
	}
	return classify(err, said)
}

// --- Extensions call sudo themselves, so they need a terminal there.

// sudoRefresh is how often, in seconds, sudo is reminded of the password
// while an extension installs.
var sudoRefresh = "60"

var errSudoAgain = errors.New("sudo asked for the password again, and it is only sent once")

// extendSudoScript authorizes sudo before install, with the echo off, and only
// if there is something to install. prompt marks where to send the password,
// authorized that sudo took it, or that none is needed.
func extendSudoScript(name string, settings [][2]string, prompt, authorized string) string {
	say := "printf '%s\\n' '" + authorized + "'; "
	// A script that traces itself would show the marks before sudo asks.
	before := "set +xv; stty -echo; LC_ALL=C sudo -S -v -p '" + prompt + "'; " +
		// A later sudo that asks shows the same mark, instead of waiting forever.
		"export SUDO_PROMPT='" + prompt + "'; " + say +
		"(while sleep " + sudoRefresh + "; do sudo -n -v || :; done) </dev/null >/dev/null 2>&1 & alive=$!; " +
		"trap 'kill $alive 2>/dev/null' EXIT; "
	return extendHead(name, settings) + extendTail(name, say, before, "install </dev/null")
}

func (r Client) accepted() {
	if r.Accepted != nil {
		r.Accepted()
	}
}

// opening passes on what a command prints, but for the line that says sudo
// let it start.
type opening struct {
	w     io.Writer
	mark  string
	found func()
	held  []byte // the line being read, until the mark is seen
	done  bool
}

func (o *opening) Write(p []byte) (int, error) {
	if o.done {
		return o.w.Write(p)
	}
	o.held = append(o.held, p...)
	for !o.done {
		i := bytes.IndexByte(o.held, '\n')
		if i < 0 {
			return len(p), nil
		}
		if line := o.held[:i+1]; strings.TrimRight(string(line), "\r\n") == o.mark {
			o.done = true
			o.found()
		} else {
			o.w.Write(line)
		}
		o.held = o.held[i+1:]
	}
	o.flush()
	return len(p), nil
}

func (o *opening) flush() {
	if len(o.held) > 0 {
		o.w.Write(o.held)
		o.held = nil
	}
}

// screen reads what the other Mac's terminal shows: it takes out the marks
// and carriage returns, and passes on whole lines.
type screen struct {
	out                io.Writer
	prompt, authorized string
	onPrompt           func()
	onAuthorized       func()
	line               []byte
	skip               bool // the line end that follows a mark
	ok                 bool // sudo took the password
	said               tail // what was passed on
}

func (t *screen) Write(p []byte) (int, error) {
	for _, b := range p {
		switch b {
		case '\r':
		case '\n':
			if !t.skip || len(t.line) > 0 {
				t.line = append(t.line, b)
				t.flush()
			}
			t.skip = false
		default:
			t.skip = false
			t.line = append(t.line, b)
			switch {
			case bytes.HasSuffix(t.line, []byte(t.prompt)):
				t.line, t.skip = t.line[:len(t.line)-len(t.prompt)], true
				t.flush()
				t.onPrompt()
			case bytes.HasSuffix(t.line, []byte(t.authorized)):
				t.line, t.skip, t.ok = t.line[:len(t.line)-len(t.authorized)], true, true
				t.flush()
				t.onAuthorized()
			case len(t.line) > 4096: // a progress bar never ends its line
				t.flush()
			}
		}
	}
	return len(p), nil
}

func (t *screen) flush() {
	if len(t.line) == 0 {
		return
	}
	t.said.Write(t.line)
	if t.out != nil {
		t.out.Write(t.line)
	}
	t.line = t.line[:0]
}

func mark() (string, error) {
	b := make([]byte, 8)
	_, err := rand.Read(b)
	return "tentacles-" + hex.EncodeToString(b) + ":", err
}

func (r Client) extendWithPassword(ctx context.Context, name string, settings [][2]string) error {
	prompt, err := mark()
	if err != nil {
		return err
	}
	authorized, err := mark()
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	args := append(options(), "-tt", string(r.Host), "/bin/sh -c "+Quote(extendSudoScript(name, settings, prompt, authorized)))
	c := exec.CommandContext(ctx, "ssh", args...)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	t := &screen{out: r.Out, prompt: prompt, authorized: authorized, said: tail{max: 64 << 10}, onAuthorized: r.accepted}
	sent := false
	var refused error
	t.onPrompt = func() {
		switch {
		case refused != nil:
			return
		case t.ok:
			refused = errSudoAgain
		case sent:
			refused = ErrPassword
		default:
			p, err := r.password()
			if err != nil {
				refused = err
				break
			}
			defer clear(p)
			sent = true
			// An error here means ssh has ended, which Run reports.
			in.Write(p)
			io.WriteString(in, "\n")
			return
		}
		stop() // ends ssh, and with it what waits for a password there
	}
	errOut := &tail{max: 64 << 10}
	c.Stdout, c.Stderr = t, errOut
	c.WaitDelay = waitDelay
	err = c.Run()
	t.flush()
	said := t.said.String()
	switch {
	case refused != nil:
		return &Error{Kind: refused, Detail: lastLine(said), text: refused.Error()}
	case err == nil:
		return nil
	case sent && !t.ok && notAdmin(said):
		return failure(ErrNotAdmin, lastLine(said))
	case sent && !t.ok && wrongPassword(said):
		return failure(ErrPassword, lastLine(said))
	}
	err = classify(err, errOut.String())
	var e *Error
	if errors.As(err, &e) && e.Kind != ErrNoAnswer && e.Kind != ErrKeyChanged {
		// What failed is the extension, whatever its exit code.
		e.Kind, e.Detail = nil, lastLine(said)
	}
	return err
}
