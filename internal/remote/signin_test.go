package remote

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const token = "sk-new-4f9a"

// claudeThere is a Mac whose Claude Code does what claude.sh says. The fake
// comes first in every PATH, so that the real one can never run.
func claudeThere(t *testing.T, does string) *fake {
	f := newFake(t)
	for _, dir := range []string{filepath.Join(f.remote, ".local", "bin"), filepath.Join(f.dir, "bin")} {
		f.script(filepath.Join(dir, "claude"), `echo "$*" >>"$FAKE/claude.log"
. "$FAKE/claude.sh"`)
	}
	f.write("claude.sh", does)
	f.write("ssh.sh", `HOME=$FAKE/remote exec /bin/sh -c "$last"`)
	return f
}

func (f *fake) stored() string {
	return f.read("remote/.config/tentacles/claude-token")
}

func (f *fake) noToken(err error) {
	f.t.Helper()
	for where, s := range map[string]string{
		"a command line or environment": f.read("calls"), "the output": f.out.String(),
		"claude's arguments": f.read("claude.log"), "the error": fmt.Sprintf("%v %#v", err, err),
	} {
		if strings.Contains(s, token) {
			f.t.Error("token in", where)
		}
	}
}

const refuses = `echo '{"type":"result","is_error":true,"result":"Failed to authenticate. API Error: 401 authentication_error"}'; exit 1`

func TestSignInTriesTheToken(t *testing.T) {
	for _, c := range []struct {
		name, claude, before, after string
		want                        error
		fails                       bool
	}{
		{"accepted", `echo '{"is_error":false,"result":"ok"}'`, "sk-old", token, nil, false},
		{"refused, the earlier one comes back", refuses, "sk-old", "sk-old", ErrBadToken, true},
		{"refused, there was none", refuses, "", "", ErrBadToken, true},
		{"refused in plain words", `echo 'Invalid API key · Please run /login' >&2; exit 1`, "sk-old", "sk-old", ErrBadToken, true},
		{"another failure keeps it", `echo "boom $CLAUDE_CODE_OAUTH_TOKEN" >&2; exit 2`, "sk-old", token, nil, true},
		{"an error it reports itself", `echo '{"is_error":true,"result":"API Error: 529 overloaded"}'`, "sk-old", token, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := claudeThere(t, c.claude)
			if c.before != "" {
				f.write("remote/.config/tentacles/claude-token", c.before)
			}
			err := f.client().SignIn(t.Context(), token)
			f.noToken(err)
			if (err != nil) != c.fails || c.want != nil && !errors.Is(err, c.want) || c.want == nil && errors.Is(err, ErrBadToken) {
				t.Fatal(err)
			}
			if got := f.stored(); got != c.after {
				t.Fatalf("stored %q, want %q", got, c.after)
			}
			if _, err := os.Stat(filepath.Join(f.remote, ".config", "tentacles", "claude-token.old")); !os.IsNotExist(err) {
				t.Fatal("a copy of the old token was left")
			}
			// Claude Code once, with no tools and a tiny prompt.
			if got := f.read("claude.log"); got != "-p --output-format json --tools  --strict-mcp-config -- Reply with the word ok.\n" {
				t.Fatalf("%q", got)
			}
		})
	}
}

func TestSignInDoesNotWaitForEver(t *testing.T) {
	if signInLimit != 60*time.Second {
		t.Fatal(signInLimit)
	}
	signInLimit = 500 * time.Millisecond
	defer func() { signInLimit = 60 * time.Second }()
	f := claudeThere(t, "exec sleep 20")
	err := f.client().SignIn(t.Context(), token)
	f.noToken(err)
	if !errors.Is(err, ErrNoAnswer) || f.stored() != token {
		t.Fatal(err, f.stored())
	}
}

func TestSignInChecksTheToken(t *testing.T) {
	f := claudeThere(t, "")
	for _, bad := range []string{"", "a b", "a\nb"} {
		if err := f.client().SignIn(t.Context(), bad); !errors.Is(err, ErrBadToken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(f.calls()) != 0 {
		t.Fatal(f.calls())
	}
}
