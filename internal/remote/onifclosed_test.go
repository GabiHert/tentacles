package remote

import (
	"errors"
	"strings"
	"testing"
)

func TestOnIfClosed(t *testing.T) {
	f := newFake(t)
	r := f.client()
	f.write("ssh.sh", `printf '%s' "$last" >"$FAKE/script"`)
	if err := r.OnIfClosed(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		script string
		want   error
	}{
		{"echo 'tentacles: the lid is open' >&2; exit 3", ErrLidOpen},
		{"exit 255", ErrNoAnswer},
		{"echo 'tentacles: too many arguments' >&2; exit 1", nil},
	} {
		f.write("ssh.sh", c.script)
		err := r.OnIfClosed(t.Context())
		if err == nil || c.want != nil && !errors.Is(err, c.want) || c.want == nil && errors.Is(err, ErrLidOpen) {
			t.Errorf("%s: %v", c.script, err)
		}
	}
	f.write("ssh.sh", `printf '%s' "$last" >"$FAKE/script"`)
	r.OnIfClosed(t.Context())
	if got := f.read("script"); !strings.HasSuffix(got, "tentacles on --if-closed") {
		t.Error(got)
	}
}
