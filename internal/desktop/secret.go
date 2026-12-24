package desktop

// Passwords on their way from the window to ssh, and what a long command
// prints meanwhile.

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"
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
