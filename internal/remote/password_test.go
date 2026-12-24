package remote

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// --- Deploy and Prepare: one command under sudo.

const runSudoHere = `case "$last" in
*"sudo -S"*) HOME=$FAKE/remote; cd "$HOME" && exec /bin/sh -c "$last" ;;
esac`

func (f *fake) staged() {
	f.script(filepath.Join(f.remote, ".cache", "tentacles-new"), `echo "ran $*"; cat`)
	f.write("ssh.sh", runSudoHere)
}

func TestPrepareAndDeployWithAPassword(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(Client) error
		cmd  string
	}{
		{"prepare", func(r Client) error { return r.Prepare(t.Context()) }, "prepare"},
		{"deploy", func(r Client) error { return r.Deploy(t.Context()) }, "install"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.staged()
			if err := c.do(f.client()); err != nil {
				t.Fatal(err, f.out.String())
			}
			// Nothing is left on stdin for the command to read.
			if got := f.out.String(); got != "ran "+c.cmd+" --user jobs\n" {
				t.Fatalf("%q", got)
			}
			var sudo, scp string
			for _, l := range f.calls() {
				if strings.Contains(l, "sudo -S") {
					sudo = l
				}
				if strings.HasPrefix(l, "scp ") {
					scp = l
				}
			}
			if !strings.Contains(sudo, "sudo -k; sudo -S -p '' /bin/sh -c ") || !strings.Contains(sudo, " ./.cache/tentacles-new "+c.cmd+" --user 'jobs'") ||
				strings.Contains(sudo, "[-t]") || strings.Contains(sudo, "[-n]") || !strings.Contains(sudo, "[BatchMode=yes]") {
				t.Error(sudo)
			}
			if !strings.Contains(scp, "["+os.Args[0]+"] [jobs@office-mac.local:.cache/tentacles-new]") {
				t.Error("Binary not copied:", scp)
			}
			f.strict(t, "ssh", "scp")
		})
	}
}

func TestSudoRefuses(t *testing.T) {
	for _, c := range []struct {
		name, flag, password string
		want                 error
		attempts             int
	}{
		{"wrong password", "", "nope", ErrPassword, 1},
		{"empty password", "", "", ErrPassword, 0},
		{"two lines", "", "a\nb", ErrPassword, 0},
		{"not an administrator", "notadmin", password, ErrNotAdmin, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.staged()
			if c.flag != "" {
				f.write(c.flag, "")
			}
			r := f.client()
			r.Password = func() ([]byte, error) { return []byte(c.password), nil }
			err := r.Prepare(t.Context())
			f.noLeak(err)
			if !errors.Is(err, c.want) {
				t.Fatal(err)
			}
			if n := strings.Count(f.read("sudo.log"), "attempt"); n != c.attempts {
				t.Fatal("attempts:", n)
			}
			if strings.Contains(f.out.String(), "ran ") {
				t.Fatal("the command ran")
			}
		})
	}
}

// A command that fails is not a wrong password.
func TestSudoCommandFailure(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", runSudoHere)
	f.script(filepath.Join(f.remote, ".cache", "tentacles-new"), `echo 'tentacles: daemon: broken' >&2; exit 1`)
	err := f.client().Prepare(t.Context())
	var e *Error
	if errors.Is(err, ErrPassword) || errors.Is(err, ErrNotAdmin) || !errors.As(err, &e) || e.Detail != "tentacles: daemon: broken" {
		t.Fatal(err, e)
	}
}

func TestWithoutAPasswordSudoAsksInTheTerminal(t *testing.T) {
	f := newFake(t)
	r := f.client()
	r.Password = nil
	if err := r.Deploy(t.Context()); err != nil {
		t.Fatal(err)
	}
	calls := f.calls()
	if last := calls[len(calls)-1]; !strings.Contains(last, "[-t] [jobs@office-mac.local] [sudo ./.cache/tentacles-new install --user 'jobs']") {
		t.Fatal(last)
	}
}

// --- LetIn: ssh-copy-id asks through the askpass helper.

const copyID = `pw=$("$SSH_ASKPASS" "jobs@office-mac.local's password: ") || { echo refused >&2; exit 1; }
stat -f %Lp "$TENTACLES_ASKPASS" "$(dirname "$TENTACLES_ASKPASS")" >"$FAKE/modes"
echo "$TENTACLES_ASKPASS" >"$FAKE/socket"
[ "$(printf %s "$pw" | shasum | cut -c1-40)" = "$(cat "$FAKE/good")" ] && { touch "$FAKE/copied"; exit 0; }
"$SSH_ASKPASS" "(jobs@office-mac.local) Password:" >/dev/null && echo answered-twice >>"$FAKE/twice"
echo 'jobs@office-mac.local: Permission denied (publickey,password,keyboard-interactive).' >&2
exit 1`

const reachableOnceCopied = `[ -f "$FAKE/copied" ] || { echo 'jobs@office-mac.local: Permission denied (publickey,password).' >&2; exit 255; }`

func TestLetIn(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", reachableOnceCopied)
	f.write("ssh-copy-id.sh", copyID)
	r := f.client()
	if err := r.LetIn(t.Context()); err != nil {
		t.Fatal(err, f.out.String())
	}
	if f.asked != 1 || f.read("modes") != "600\n700\n" {
		t.Fatal(f.asked, f.read("modes"))
	}
	socket := strings.TrimSpace(f.read("socket"))
	if _, err := os.Stat(filepath.Dir(socket)); !os.IsNotExist(err) {
		t.Fatal("the socket folder was left behind", socket, err)
	}
	env := f.read("calls")
	for _, want := range []string{"SSH_ASKPASS_REQUIRE=force", "SSH_ASKPASS=" + os.Args[0], "HOME=" + f.home + "\n",
		"[-o] [NumberOfPasswordPrompts=1]", "[-o] [StrictHostKeyChecking=yes]", "[-o] [IdentitiesOnly=yes]", "[-i] [" + f.home + "/.ssh/id_ed25519.pub]", "[-F] [none]"} {
		if !strings.Contains(env, want) {
			t.Error("missing", want)
		}
	}
	// Already let in: nothing to do, and no password asked.
	if err := r.LetIn(t.Context()); err != nil || f.asked != 1 {
		t.Fatal(err, f.asked)
	}
}

func TestLetInWrongPasswordIsOneTry(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", reachableOnceCopied)
	f.write("ssh-copy-id.sh", copyID)
	r := f.client()
	r.Password = func() ([]byte, error) { f.asked++; return []byte("nope"), nil }
	err := r.LetIn(t.Context())
	if !errors.Is(err, ErrPassword) || f.asked != 1 || f.read("twice") != "" {
		t.Fatal(err, f.asked, f.read("twice"))
	}
}

func TestAskPassOnlyAnswersAPasswordPrompt(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", reachableOnceCopied)
	f.write("ssh-copy-id.sh", `for p in "Are you sure you want to continue connecting (yes/no/[fingerprint])? " "Enter passphrase for key '/x/password': "; do
	"$SSH_ASKPASS" "$p" && echo answered >>"$FAKE/twice"
done
echo 'ssh: connect to host office-mac.local port 22: Operation timed out' >&2
exit 1`)
	err := f.client().LetIn(t.Context())
	if !errors.Is(err, ErrNoAnswer) || f.asked != 0 || f.read("twice") != "" {
		t.Fatal(err, f.asked, f.read("twice"))
	}
}

func TestLetInWithoutAPassword(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", reachableOnceCopied)
	f.write("ssh-copy-id.sh", `touch "$FAKE/copied"`)
	r := f.client()
	r.Password = nil
	if err := r.LetIn(t.Context()); err != nil {
		t.Fatal(err)
	}
	env := f.read("calls")
	if strings.Contains(env, "SSH_ASKPASS_REQUIRE=force") {
		t.Fatal("askpass in a terminal")
	}
	// In a terminal ssh may still ask about a new key.
	for l := range strings.Lines(env) {
		if strings.HasPrefix(l, "ssh-copy-id [") && strings.Contains(l, "StrictHostKeyChecking") {
			t.Fatal(l)
		}
	}
}

// --- Extend: a script that calls sudo itself, in a real pseudo terminal.

const terminal = `case " $* " in
*" -tt "*) HOME=$FAKE/remote exec /usr/bin/script -q /dev/null /bin/sh -c "$last" ;;
*) case "$last" in *"cat >"*) HOME=$FAKE/remote exec /bin/sh -c "$last" ;; esac ;;
esac`

const extension = `check() { [ -e "$HOME/done" ]; }
install() {
	echo "step one"
	for i in $(seq 100); do [ -e "$FAKE/streamed" ] && break; sleep 0.05; done
	[ -e "$FAKE/streamed" ] || { echo 'not streamed'; return 1; }
	sleep 0.5
	sudo sh -c 'echo as root'
	read -r line || echo "nothing to read, size $SIZE"
	touch "$HOME/done"
}`

func (f *fake) extend(script string) error {
	f.write("ssh.sh", terminal)
	f.out.seen = func(s string) {
		if strings.Contains(s, "step one\n") {
			os.WriteFile(filepath.Join(f.dir, "streamed"), nil, 0o600)
		}
	}
	ctx, stop := contextWithTimeout(f.t, 30*time.Second)
	defer stop()
	err := f.client().Extend(ctx, "thing", script, [][2]string{{"SIZE", "4"}})
	f.noLeak(err)
	if ctx.Err() != nil {
		f.t.Fatal("it hung:", f.out.String())
	}
	return err
}

func (f *fake) kept() bool {
	_, err := os.Stat(filepath.Join(f.remote, ".tentacles", "extensions", "thing.sh"))
	return err == nil
}

func TestExtendWithAPassword(t *testing.T) {
	old := sudoRefresh
	sudoRefresh = "0.1"
	defer func() { sudoRefresh = old }()
	f := newFake(t)
	if err := f.extend(extension); err != nil {
		t.Fatal(err, f.out.String())
	}
	f.strict(t, "ssh")
	want := "step one\nas root\nnothing to read, size 4\ninstalled\n"
	if got := f.out.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if f.asked != 1 || !f.kept() || !strings.Contains(f.read("sudo.log"), "keepalive") {
		t.Fatal(f.asked, f.kept(), f.read("sudo.log"))
	}
}

func TestExtendThatAlreadyWorksAsksNothing(t *testing.T) {
	f := newFake(t)
	f.write("remote/done", "")
	if err := f.extend(extension); err != nil {
		t.Fatal(err, f.out.String())
	}
	if got := f.out.String(); got != "already working\n" || f.asked != 0 || !f.kept() || f.read("sudo.log") != "" {
		t.Fatalf("%q %d", got, f.asked)
	}
}

func TestExtendRefused(t *testing.T) {
	for _, c := range []struct {
		name, flag, password string
		want                 error
	}{
		{"wrong password", "", "nope", ErrPassword},
		{"not an administrator", "notadmin", password, ErrNotAdmin},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			if c.flag != "" {
				f.write(c.flag, "")
			}
			f.write("ssh.sh", terminal)
			r := f.client()
			r.Password = func() ([]byte, error) { f.asked++; return []byte(c.password), nil }
			err := r.Extend(t.Context(), "thing", extension, nil)
			f.noLeak(err)
			if !errors.Is(err, c.want) || f.asked != 1 || f.kept() || strings.Contains(f.out.String(), "step one") {
				t.Fatal(err, f.asked, f.out.String())
			}
			if n := strings.Count(f.read("sudo.log"), "attempt"); n != 1 {
				t.Fatal("attempts:", n)
			}
		})
	}
}

func TestExtendThatTracesItself(t *testing.T) {
	f := newFake(t)
	if err := f.extend("set -x\ncheck() { [ -e \"$HOME/done\" ]; }\ninstall() { sudo true; touch \"$HOME/done\"; }"); err != nil {
		t.Fatal(err, f.out.String())
	}
}

// If sudo forgets mid way, the password is not sent again and nothing hangs.
func TestExtendWhenSudoAsksAgain(t *testing.T) {
	f := newFake(t)
	err := f.extend("check() { false; }\ninstall() { sudo -k; sudo true; echo went on; }")
	if err == nil || errors.Is(err, ErrPassword) || !strings.Contains(err.Error(), "sudo asked for the password again") || f.asked != 1 {
		t.Fatal(err, f.asked)
	}
	if n := strings.Count(f.read("sudo.log"), "attempt"); n != 1 {
		t.Fatal("attempts:", n)
	}
}

func TestExtendFailure(t *testing.T) {
	f := newFake(t)
	err := f.extend("check() { false; }\ninstall() { echo 'no space left'; false; echo went on; }")
	var e *Error
	if !errors.As(err, &e) || e.Detail != "no space left" || f.kept() || strings.Contains(f.out.String(), "went on") {
		t.Fatal(err, f.out.String())
	}
}

// prepare closes password login for the job user, so a Mac set up before
// refuses a new laptop without ever asking.
func TestLetInOnAMacThatOnlyTakesKeys(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", reachableOnceCopied)
	f.write("ssh-copy-id.sh", `echo 'jobs@office-mac.local: Permission denied (publickey).' >&2; exit 1`)
	err := f.client().LetIn(t.Context())
	if !errors.Is(err, ErrKeyOnly) || errors.Is(err, ErrNoAnswer) || f.asked != 0 {
		t.Fatal(err, f.asked)
	}
	if got := err.Error(); !strings.Contains(got, "answered") || !strings.Contains(got, "keys it already knows") {
		t.Fatal(got)
	}
}

// strict is that no call would go on with a changed host key, whatever the
// person's own ssh configuration says.
func (f *fake) strict(t *testing.T, tools ...string) {
	t.Helper()
	seen := map[string]bool{}
	for _, l := range f.calls() {
		tool, _, _ := strings.Cut(l, " ")
		seen[tool] = true
		if !strings.Contains(l, "StrictHostKeyChecking=yes") {
			t.Error("not strict:", l)
		}
	}
	for _, tool := range tools {
		if !seen[tool] {
			t.Error("never ran", tool)
		}
	}
}
