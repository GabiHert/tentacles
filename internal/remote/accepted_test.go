package remote

import (
	"path/filepath"
	"strings"
	"testing"
)

// accepted counts the calls and remembers what had been printed by then.
func (f *fake) accepted(r *Client) (calls *[]string) {
	calls = new([]string)
	r.Accepted = func() { *calls = append(*calls, f.out.String()) }
	return calls
}

// Accepted comes when sudo has taken the password, before the command says
// anything, and never for a password it refused.
func TestAcceptedByPrepare(t *testing.T) {
	for _, c := range []struct {
		name, flag, password string
		calls                int
	}{
		{"right password", "", password, 1},
		{"no password needed", "nopasswd", password, 1},
		{"wrong password", "", "nope", 0},
		{"not an administrator", "notadmin", password, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.write("ssh.sh", runSudoHere)
			// It reads its input, where nothing of the password may be left.
			f.script(filepath.Join(f.remote, ".cache", "tentacles-new"), `echo "ran $*"; cat`)
			if c.flag != "" {
				f.write(c.flag, "")
			}
			r := f.client()
			r.Password = func() ([]byte, error) { return []byte(c.password), nil }
			calls := f.accepted(&r)
			err := r.Prepare(t.Context())
			if len(*calls) != c.calls || (err == nil) != (c.calls == 1) {
				t.Fatal(len(*calls), err)
			}
			if c.calls == 1 && ((*calls)[0] != "" || f.out.String() != "ran prepare --user jobs\n") {
				t.Fatalf("%q then %q", (*calls)[0], f.out.String())
			}
		})
	}
}

func TestAcceptedByExtend(t *testing.T) {
	for _, c := range []struct {
		name, flag, password string
		done                 bool
		calls                int
	}{
		{"right password", "", password, false, 1},
		{"no password needed", "nopasswd", password, false, 1},
		{"already working", "", password, true, 1},
		{"wrong password", "", "nope", false, 0},
		{"not an administrator", "notadmin", password, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.write("ssh.sh", terminal)
			if c.flag != "" {
				f.write(c.flag, "")
			}
			if c.done {
				f.write("remote/done", "")
			}
			r := f.client()
			r.Password = func() ([]byte, error) { return []byte(c.password), nil }
			calls := f.accepted(&r)
			r.Extend(t.Context(), "thing", "check() { [ -e \"$HOME/done\" ]; }\ninstall() { echo working; touch \"$HOME/done\"; }", nil)
			if len(*calls) != c.calls {
				t.Fatal(len(*calls), f.out.String())
			}
			if c.calls == 1 && strings.Contains((*calls)[0], "working") {
				t.Fatal("told late:", (*calls)[0])
			}
		})
	}
}
