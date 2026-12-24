package remote

import (
	"errors"
	"strings"
	"testing"
)

// Control and ClaudeLogin tell failures apart like every other call, and still
// print what ssh said.
func TestControlAndLoginReadFailures(t *testing.T) {
	for _, c := range []struct {
		name, ssh string
		want      error
	}{
		{"changed key", says(255, "Host key verification failed."), ErrKeyChanged},
		{"asleep", says(255, "ssh: connect to host office-mac.local port 22: Operation timed out"), ErrNoAnswer},
		{"blocked", says(1, "tentacles: the daemon did not answer: x"), ErrBlocked},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.write("ssh.sh", c.ssh)
			r := f.client()
			for call, err := range map[string]error{
				"control": r.Control(t.Context(), "off"),
				"login":   r.ClaudeLogin(t.Context(), "sk-t"),
			} {
				if !errors.Is(err, c.want) {
					t.Error(call, err)
				}
			}
			if strings.Count(f.out.String(), "\n") != 2 {
				t.Errorf("not printed: %q", f.out.String())
			}
		})
	}
}
