package desktop

// Passwords on their way from the window to ssh, and what a long command
// prints meanwhile.

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
)

// secret is a password read from a request into bytes that can be zeroed.
type secret []byte

func (s *secret) UnmarshalJSON(b []byte) error {
	// Without an escape the bytes are the password; no string is made of them.
	if len(b) >= 2 && b[0] == '"' && bytes.IndexByte(b, '\\') < 0 {
		*s = slices.Clone(b[1 : len(b)-1])
		return nil
	}
	var v string
	err := json.Unmarshal(b, &v)
	*s = secret(v)
	return err
}

// copy is what remote.Client.Password returns: it zeroes what it gets.
func (s secret) copy() ([]byte, error) { return slices.Clone([]byte(s)), nil }

// gate says when the password of a long action was taken: at the first thing
// printed there, or a moment after it was asked for. Only then does the state
// show the action under way, because the window closes its password dialog at
// that sign.
type gate struct {
	s    *Service
	f    func() // runs with mu held
	mu   sync.Mutex
	t    *time.Timer
	done bool
}

func (s *Service) newGate(f func()) *gate { return &gate{s: s, f: f} }

func (g *gate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.done {
		return
	}
	g.done = true
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	g.f()
	g.s.publish()
}

func (g *gate) disarm() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.done = true
	if g.t != nil {
		g.t.Stop()
	}
}

func (g *gate) password(get func() ([]byte, error)) func() ([]byte, error) {
	return func() ([]byte, error) {
		g.mu.Lock()
		if !g.done && g.t == nil {
			g.t = time.AfterFunc(g.s.d.Grace, g.open)
		}
		g.mu.Unlock()
		return get()
	}
}

// complaint is sudo refusing a password or a user.
func complaint(line string) bool {
	return strings.Contains(line, "Sorry, try again") || strings.Contains(line, "incorrect password") ||
		strings.Contains(line, "sudoers")
}

type writer func([]byte)

func (w writer) Write(p []byte) (int, error) { w(p); return len(p), nil }

const logSize = 4 << 10

// logTail keeps the end of what was printed.
type logTail struct {
	mu sync.Mutex
	b  []byte
}

func (t *logTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > logSize {
		t.b = t.b[:copy(t.b, t.b[len(t.b)-logSize:])]
	}
	return len(p), nil
}

func (t *logTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.ToValidUTF8(string(t.b), "")
}
