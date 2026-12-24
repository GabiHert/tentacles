package remote

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func contextWithTimeout(t *testing.T, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.Context(), d)
}

func says(code int, stderr string) string {
	return "echo " + Quote(stderr) + " >&2; exit " + string(rune('0'+code/100)) + string(rune('0'+code/10%10)) + string(rune('0'+code%10))
}

func TestReport(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", `echo '{"version":"v1","status":{"mode":"working"},"jobs":[{"name":"p-1","state":"running"}],"extensions":["orbstack"],"claude":{"installed":true}}'`)
	got, err := f.client().Report(t.Context())
	if err != nil || got.Version != "v1" || got.Status.Mode != "working" || got.Jobs[0].Name != "p-1" || got.Extensions[0] != "orbstack" || !got.Claude.Installed {
		t.Fatal(got, err)
	}
	if c := f.calls(); !strings.HasSuffix(c[0], "[/usr/local/bin/tentacles report]") {
		t.Fatal(c)
	}
	for name, c := range map[string]struct {
		ssh  string
		want error
	}{
		"asleep":        {says(255, "ssh: connect to host office-mac.local port 22: Operation timed out"), ErrNoAnswer},
		"key changed":   {says(255, "@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@"), ErrKeyChanged},
		"not verified":  {says(255, "Host key verification failed."), ErrKeyChanged},
		"too old":       {says(1, "tentacles: unknown command: report"), ErrTooOld},
		"no tentacles":  {says(127, "zsh:1: no such file or directory: /usr/local/bin/tentacles"), ErrNotInstalled},
		"not a report":  {"echo hello", nil},
		"another error": {says(1, "tentacles: broken"), nil},
	} {
		f.write("ssh.sh", c.ssh)
		_, err := f.client().Report(t.Context())
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestJobActionsReturnData(t *testing.T) {
	f := newFake(t)
	r := f.client()
	f.write("ssh.sh", `printf '  indented\nlast\n'`)
	if s, err := r.Output(t.Context(), "p-1", 200); err != nil || s != "  indented\nlast\n" {
		t.Fatalf("%q %v", s, err)
	}
	if c := f.calls(); !strings.HasSuffix(c[0], "job logs '--tail=200' '--follow=false' '--' 'p-1']") {
		t.Fatal(c)
	}
	f.write("ssh.sh", "")
	if err := errors.Join(r.CancelJob(t.Context(), "p-1"), r.CleanJobs(t.Context(), true)); err != nil {
		t.Fatal(err)
	}
	if f.out.String() != "" {
		t.Fatal("printed", f.out.String())
	}
	for stderr, want := range map[string]error{
		"tentacles: a job is already running: p-1":                                   ErrBusy,
		"tentacles: the Mac is stopped: close its lid and connect the charger":       ErrBlocked,
		"tentacles: the daemon did not answer: dial unix: no such file or directory": ErrBlocked,
	} {
		f.write("ssh.sh", says(1, stderr))
		if err := r.CleanJobs(t.Context(), false); !errors.Is(err, want) {
			t.Error(stderr, err)
		}
	}
	f.write("ssh.sh", says(1, "tentacles: p-1 is not running"))
	err := r.CancelJob(t.Context(), "p-1")
	var e *Error
	if !errors.As(err, &e) || e.Detail != "tentacles: p-1 is not running" || err.Error() != "the command failed on the other Mac (exit code 1)" {
		t.Fatal(err)
	}
	f.write("ssh.sh", says(255, "Connection to office-mac.local closed by remote host."))
	if _, err := r.Output(t.Context(), "p-1", 1); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
}

func project(t *testing.T) string {
	dir := filepath.Join(t.TempDir(), "My Project")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestStartJobRemembersTheFolder(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", `case "$last" in *"job start"*) echo my-project-0102-030405 ;; esac`)
	r := f.client()
	r.Dir = project(t)
	name, err := r.StartJob(t.Context(), ShellCommand("npm ci && npm test"))
	if err != nil || name != "my-project-0102-030405" || f.out.String() != "" {
		t.Fatal(name, err, f.out.String())
	}
	calls := f.calls()
	if !strings.HasSuffix(calls[len(calls)-1], `job start 'my-project' 'sh' '-c' 'npm ci && npm test']`) {
		t.Fatal(calls)
	}
	path := filepath.Join(f.home, ".config", "tentacles", "projects.json")
	got, err := Projects()
	if fi, serr := os.Stat(path); err != nil || serr != nil || fi.Mode().Perm() != 0o600 || !reflect.DeepEqual(got, map[string]string{"my-project": r.Dir}) {
		t.Fatal(got, err, serr)
	}
	// The command prints the name, as before.
	if err := r.Run(t.Context(), []string{"true"}); err != nil || f.out.String() != name+"\n" {
		t.Fatal(err, f.out.String())
	}
	// Failing to remember must not fail the job.
	os.Remove(path)
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.StartJob(t.Context(), []string{"true"}); err != nil {
		t.Fatal(err)
	}
}

func TestPullTo(t *testing.T) {
	f := newFake(t)
	r := f.client()
	r.Dir = project(t)
	if err := r.PullTo(t.Context(), "other", "out/model.pt"); err != nil {
		t.Fatal(err)
	}
	c := f.calls()
	if !strings.HasSuffix(c[0], "[jobs@office-mac.local:.tentacles/projects/other/out/model.pt] ["+r.Dir+"/out/]") {
		t.Fatal(c)
	}
	for _, bad := range [][2]string{{"../x", "a"}, {"a b", "a"}, {"p", "../a"}, {"p", "a;b"}} {
		if err := r.PullTo(t.Context(), bad[0], bad[1]); err == nil {
			t.Error("accepted", bad)
		}
	}
	f.strict(t, "rsync")
	f.write("rsync.sh", says(255, "ssh: connect to host office-mac.local port 22: Connection refused"))
	if err := r.PullTo(t.Context(), "p", "a"); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
}

// The message is the one this Mac's own rsync prints.
func TestPullMissingPath(t *testing.T) {
	f := newFake(t)
	os.Remove(filepath.Join(f.dir, "bin", "rsync"))
	// ssh runs the far side of rsync here, in the folder of the other Mac.
	f.write("ssh.sh", `while [ "$1" != jobs@office-mac.local ] && [ "$1" != office-mac.local ]; do shift; done
shift; [ "$1" != rsync ] || { cd "$FAKE/remote" && exec /bin/sh -c "$*"; }`)
	f.write("remote/.tentacles/projects/p/there", "x")
	r := f.client()
	r.Dir = project(t)
	if err := r.PullTo(t.Context(), "p", "there"); err != nil {
		t.Fatal(err, f.out.String())
	}
	if err := r.PullTo(t.Context(), "p", "gone"); !errors.Is(err, ErrMissingPath) {
		t.Fatal(err, f.out.String())
	}
}

func TestCheckExtensions(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", `HOME=$FAKE/remote exec /bin/sh -c "$last"`)
	r := f.client()
	if got, err := r.CheckExtensions(t.Context()); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	f.write("remote/.tentacles/extensions/good.sh", "check() { echo fine; }")
	// What it leaves running holds nothing open.
	f.write("remote/.tentacles/extensions/bad.sh", "check() { sleep 20 & echo '| why'; echo more >&2; false; }")
	start := time.Now()
	got, err := r.CheckExtensions(t.Context())
	if err != nil || !reflect.DeepEqual(got, []Check{{Name: "bad", Log: "| why\nmore\n"}, {Name: "good", OK: true}}) {
		t.Fatalf("%+v %v", got, err)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Error("waited for what the check left running:", took)
	}
	if left, _ := filepath.Glob(filepath.Join(f.dir, "remote/.tentacles/extensions/.check*")); len(left) != 0 {
		t.Error("left behind", left)
	}
	got, err = r.CheckExtensions(t.Context(), "good", "absent")
	if err != nil || !reflect.DeepEqual(got, []Check{{Name: "good", OK: true}}) {
		t.Fatal(got, err)
	}
	if _, err := r.CheckExtensions(t.Context(), "a;id"); err == nil {
		t.Fatal("accepted a command as a name")
	}
}

func TestTentaclesHomeKeepsSSHAway(t *testing.T) {
	f := newFake(t)
	r := f.client()
	r.Dir = project(t)
	f.write("ssh.sh", `case "$last" in *"job start"*) echo x-1 ;; esac`)
	if _, err := r.StartJob(t.Context(), []string{"true"}); err != nil {
		t.Fatal(err)
	}
	known := "UserKnownHostsFile=" + f.home + "/.ssh/known_hosts"
	for _, l := range f.calls() {
		if strings.HasPrefix(l, "ssh ") && !(strings.Contains(l, "[-F] [none]") && strings.Contains(l, "["+known+"]") && strings.Contains(l, "["+f.home+"/.ssh/id_ed25519]")) {
			t.Error(l)
		}
		if !strings.Contains(l, "IdentitiesOnly=yes") {
			t.Error("the agent's keys may be offered:", l)
		}
		if strings.HasPrefix(l, "rsync ") && !(strings.Contains(l, "-F none") && strings.Contains(l, known)) {
			t.Error(l)
		}
	}
	f.strict(t, "ssh", "rsync")
	t.Setenv("TENTACLES_HOME", "")
	if got := options(); !reflect.DeepEqual(got, sshOptions) {
		t.Fatal(got)
	}
}

func TestEnsureKey(t *testing.T) {
	f := newFake(t)
	f.write("ssh-keygen.sh", `: >"$last"`)
	r := f.client()
	for range 2 {
		if err := r.EnsureKey(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	c := f.calls()
	if len(c) != 1 || !strings.HasSuffix(c[0], "[-t] [ed25519] [-N] [] [-f] ["+f.home+"/.ssh/id_ed25519]") {
		t.Fatal(c)
	}
}

func key(b byte) string {
	var blob []byte
	for _, s := range []string{"ssh-ed25519", strings.Repeat(string(rune(b)), 32)} {
		blob = binary.BigEndian.AppendUint32(blob, uint32(len(s)))
		blob = append(blob, s...)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
}

func TestHostKey(t *testing.T) {
	f := newFake(t)
	f.write("ssh-keygen.sh", `exec /usr/bin/ssh-keygen "$@"`) // reads the temporary known_hosts only
	f.write("ssh-keyscan.sh", `echo "# $last:22 SSH-2.0"; echo "$last `+key('a')+`"`)
	known := filepath.Join(f.home, ".ssh", "known_hosts")
	k, err := HostKey(t.Context(), "jobs@Office-Mac.local")
	if err != nil || k.State != KeyNew || k.Address != "office-mac.local" {
		t.Fatal(k, err)
	}
	// The same fingerprint ssh shows.
	f.write("pub", key('a')+"\n")
	out, err := exec.Command("/usr/bin/ssh-keygen", "-lf", filepath.Join(f.dir, "pub")).Output()
	if err != nil || strings.Fields(string(out))[1] != k.Fingerprint {
		t.Fatal(k.Fingerprint, string(out), err)
	}
	if c := f.calls(); !strings.HasSuffix(c[0], "[-T] [5] [-t] [ed25519,ecdsa,rsa] [office-mac.local]") {
		t.Fatal(c)
	}

	// Trust writes exactly that key, on a line of its own.
	os.MkdirAll(filepath.Dir(known), 0o700)
	other := "studio.local " + key('s') // no line end
	os.WriteFile(known, []byte(other), 0o600)
	if err := Trust(k); err != nil {
		t.Fatal(err)
	}
	if err := Trust(k); err != nil {
		t.Fatal(err)
	}
	want := other + "\noffice-mac.local " + key('a') + "\n"
	if b, _ := os.ReadFile(known); string(b) != want {
		t.Fatalf("%q", b)
	}
	if k, err = HostKey(t.Context(), host); err != nil || k.State != KeyTrusted {
		t.Fatal(k, err)
	}

	f.write("ssh-keyscan.sh", `echo "$last `+key('b')+`"`)
	k, err = HostKey(t.Context(), host)
	if err != nil || k.State != KeyChanged {
		t.Fatal(k, err)
	}
	if err := Trust(k); !errors.Is(err, ErrKeyChanged) {
		t.Fatal("trusted a changed key", err)
	}
	if b, _ := os.ReadFile(known); string(b) != want {
		t.Fatalf("%q", b)
	}
	// What was shown is what is written: an altered key is refused.
	forged := k
	forged.Line = "office-mac.local " + key('c')
	forged.Address = "bedroom.local"
	if Trust(forged) == nil {
		t.Fatal("accepted a key with another fingerprint")
	}

	f.write("ssh-keyscan.sh", "exit 0")
	if _, err := HostKey(t.Context(), host); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
	for _, bad := range []Host{"office-mac.local", "jobs@-oProxyCommand=x", "jobs@a b", "jobs@"} {
		if _, err := HostKey(t.Context(), bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestShellCommand(t *testing.T) {
	b, _ := json.Marshal(ShellCommand("a b"))
	if string(b) != `["sh","-c","a b"]` {
		t.Fatal(string(b))
	}
}

func TestRunShowsWarningsWhenItWorks(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", `case "$last" in *"job ready"*) echo 'warning: ready' >&2 ;; *) echo 'warning: start' >&2; echo x-1 ;; esac`)
	f.write("rsync.sh", `echo 'warning: copy' >&2`)
	r := f.client()
	r.Dir = project(t)
	if err := r.Run(t.Context(), []string{"true"}); err != nil {
		t.Fatal(err)
	}
	if got := f.out.String(); got != "warning: ready\nwarning: copy\nwarning: start\nx-1\n" {
		t.Fatalf("%q", got)
	}
}

func TestReportWhenTheContextEnds(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", "exec sleep 20")
	ctx, stop := contextWithTimeout(t, 500*time.Millisecond)
	defer stop()
	if _, err := f.client().Report(ctx); !errors.Is(err, ErrNoAnswer) {
		t.Error("deadline:", err)
	}
	// Already over before it starts.
	if _, err := f.client().Report(ctx); !errors.Is(err, ErrNoAnswer) {
		t.Error("deadline passed:", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(500*time.Millisecond, cancel)
	if _, err := f.client().Report(ctx); err != context.Canceled {
		t.Error("cancelled:", err)
	}
}

// realKey is a key of another kind, made by the real ssh-keygen in a
// temporary folder.
func realKey(t *testing.T, kind string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "k")
	if out, err := exec.Command("/usr/bin/ssh-keygen", "-q", "-t", kind, "-N", "", "-C", "", "-f", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	b, err := os.ReadFile(path + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(b))[:2], " ")
}

// A Mac first reached long ago may be known by its RSA or ECDSA key only.
func TestHostKeyKnownByAnotherKind(t *testing.T) {
	ed, rsa, ecdsa := key('a'), realKey(t, "rsa"), realKey(t, "ecdsa")
	otherRSA, otherEC := realKey(t, "rsa"), realKey(t, "ecdsa")
	for _, c := range []struct {
		name         string
		known, shows []string
		state        KeyState
		key          string // the one whose fingerprint is shown
	}{
		{"rsa only", []string{rsa}, []string{rsa, ecdsa, ed}, KeyTrusted, rsa},
		{"ecdsa only", []string{ecdsa}, []string{rsa, ecdsa, ed}, KeyTrusted, ecdsa},
		{"rsa changed", []string{rsa}, []string{otherRSA, ecdsa, ed}, KeyChanged, otherRSA},
		{"ecdsa changed", []string{ecdsa}, []string{rsa, otherEC, ed}, KeyChanged, otherEC},
		{"one right, one wrong", []string{key('a'), rsa}, []string{otherRSA, ecdsa, ed}, KeyChanged, otherRSA},
		{"the known kind is gone", []string{rsa}, []string{ed}, KeyChanged, ed},
		{"never seen", nil, []string{rsa, ecdsa, ed}, KeyNew, ed},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.write("ssh-keygen.sh", `exec /usr/bin/ssh-keygen "$@"`)
			scan := ""
			for _, k := range c.shows {
				scan += "echo \"$last " + k + "\"\n"
			}
			f.write("ssh-keyscan.sh", scan)
			path := filepath.Join(f.home, ".ssh", "known_hosts")
			os.MkdirAll(filepath.Dir(path), 0o700)
			lines := ""
			for _, k := range c.known {
				lines += "office-mac.local " + k + "\n"
			}
			os.WriteFile(path, []byte(lines), 0o600)

			k, err := HostKey(t.Context(), host)
			if err != nil || k.State != c.state || k.Line != "office-mac.local "+c.key {
				t.Fatal(k, err)
			}
			if calls := f.calls(); !strings.HasSuffix(calls[0], "[-t] [ed25519,ecdsa,rsa] [office-mac.local]") {
				t.Fatal(calls[0])
			}
			err = Trust(k)
			switch c.state {
			case KeyChanged:
				if !errors.Is(err, ErrKeyChanged) {
					t.Fatal("trusted a changed key", err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
			}
			want := lines
			if c.state == KeyNew {
				want = "office-mac.local " + ed + "\n"
			}
			if b, _ := os.ReadFile(path); string(b) != want {
				t.Fatalf("%q", b)
			}
		})
	}
}
