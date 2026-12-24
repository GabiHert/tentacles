package remote

// No test here reaches a Mac: ssh and its friends are shell scripts that
// record what they were given, and the "other Mac" is a temporary folder.

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The test binary doubles as the askpass helper.
func TestMain(m *testing.M) {
	if s := os.Getenv("TENTACLES_ASKPASS"); s != "" {
		if err := AskPass(s, strings.Join(os.Args[1:], " "), os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

const password = `Zq7 it's "$HOME" pass\word`

const host = Host("jobs@office-mac.local")

// sudoScript stands for sudo on the other Mac.
const sudoScript = `prompt=${SUDO_PROMPT:-Password:} v= n=
while [ $# -gt 0 ]; do
	case "$1" in
	-k) [ $# = 1 ] && { rm -f "$FAKE/ticket"; exit 0; }; shift ;;
	-S) shift ;;
	-v) v=1; shift ;;
	-n) n=1; shift ;;
	-p) prompt=$2; shift 2 ;;
	*) break ;;
	esac
done
[ "$n" ] && { echo keepalive >>"$FAKE/sudo.log"; exit 0; }
if [ ! -f "$FAKE/nopasswd" ] && [ ! -f "$FAKE/ticket" ]; then
	ok=
	for i in 1 2 3; do
		printf '%s' "$prompt" >&2
		IFS= read -r pw || { echo 'sudo: no password was provided' >&2; exit 1; }
		[ -t 0 ] && echo >&2
		echo attempt >>"$FAKE/sudo.log"
		[ "$(printf %s "$pw" | shasum | cut -c1-40)" = "$(cat "$FAKE/good")" ] && { ok=1; break; }
		echo 'Sorry, try again.' >&2
	done
	[ "$ok" ] || { echo 'sudo: 3 incorrect password attempts' >&2; exit 1; }
	[ -f "$FAKE/notadmin" ] && { echo 'jobs is not in the sudoers file.' >&2; exit 1; }
	touch "$FAKE/ticket"
fi
[ "$v" ] && exit 0
exec "$@"
`

type fake struct {
	t                 *testing.T
	dir, remote, home string
	out               syncBuffer
	asked             int // times the password was asked for
}

type syncBuffer struct {
	mu   sync.Mutex
	b    bytes.Buffer
	seen func(string) // called with everything so far
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.b.Write(p)
	if s.seen != nil {
		s.seen(s.b.String())
	}
	return n, err
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, dir: t.TempDir(), home: t.TempDir()}
	f.remote = filepath.Join(f.dir, "remote")
	t.Setenv("FAKE", f.dir)
	t.Setenv("TENTACLES_HOME", f.home)
	bin := filepath.Join(f.dir, "bin")
	for _, name := range []string{"ssh", "scp", "rsync", "ssh-copy-id", "ssh-keygen", "ssh-keyscan"} {
		f.script(filepath.Join(bin, name), `{ printf '%s' "`+name+`"; printf ' [%s]' "$@"; echo; env; } >>"$FAKE/calls"
for last; do :; done
[ ! -f "$FAKE/`+name+`.sh" ] || . "$FAKE/`+name+`.sh"`)
	}
	// Twice, so that the fake sudo comes first whatever a script does to PATH.
	f.script(filepath.Join(bin, "sudo"), sudoScript)
	f.script(filepath.Join(f.remote, ".local", "bin", "sudo"), sudoScript)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	f.write("good", fmt.Sprintf("%x\n", sha1.Sum([]byte(password))))
	t.Cleanup(f.noPassword)
	return f
}

func (f *fake) script(path, body string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) write(name, content string) {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.dir, name))
	return string(b)
}

// calls is what the fakes were run with, without their environment.
func (f *fake) calls() (c []string) {
	for l := range strings.Lines(f.read("calls")) {
		if tool, _, ok := strings.Cut(l, " ["); ok && (strings.HasPrefix(tool, "ssh") || tool == "scp" || tool == "rsync") {
			c = append(c, strings.TrimSuffix(l, "\n"))
		}
	}
	return c
}

func (f *fake) client() Client {
	return Client{Host: host, Out: &f.out, Err: &f.out, Binary: os.Args[0],
		Password: func() ([]byte, error) { f.asked++; return []byte(password), nil }}
}

// noPassword looks for the password in everything the test left behind.
func (f *fake) noPassword() {
	leaked := func(s string) bool { return strings.Contains(s, "Zq7") }
	if leaked(f.out.String()) {
		f.t.Errorf("password in the output: %s", f.out.String())
	}
	for _, dir := range []string{f.dir, f.home} {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if b, _ := os.ReadFile(p); leaked(string(b)) {
					f.t.Errorf("password in %s", p)
				}
			}
			return nil
		})
	}
}

func (f *fake) noLeak(err error) {
	f.t.Helper()
	if err != nil && strings.Contains(fmt.Sprintf("%v %#v", err, err), "Zq7") {
		f.t.Error("password in the error")
	}
}
