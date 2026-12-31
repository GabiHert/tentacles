// Package fakemac stands for borrowed Macs in tests and in the dev server: it
// puts fake ssh, scp, rsync, ssh-copy-id, ssh-keygen and ssh-keyscan first in
// PATH. They act on one JSON file per Mac and never reach the network.
//
// The fakes are the program that made them, run again: it must call Main
// before anything else.
package fakemac

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tentacles/internal/remote"
	"tentacles/internal/report"
)

// Mac is one pretend Mac. Change it with World.Set while the fakes use it.
type Mac struct {
	PasswordSum string `json:"password_sum"` // see Sum
	NotAdmin    bool   `json:"not_admin,omitempty"`
	LetIn       bool   `json:"let_in"` // this Mac's key logs in there

	KeyOnly      bool `json:"key_only,omitempty"` // takes no password
	Down         bool `json:"down,omitempty"`     // does not answer
	Cable        bool `json:"cable,omitempty"`    // a cable goes there too
	KeyChanged   bool `json:"key_changed,omitempty"`
	TooOld       bool `json:"too_old,omitempty"` // no "report" command
	NotInstalled bool `json:"not_installed,omitempty"`
	DelayMS      int  `json:"delay_ms,omitempty"` // of every ssh, scp and rsync

	// Slots is how many jobs run at once, the others wait: 2 if 0. OneJob is
	// a Mac of the version before, which runs one and queues none.
	Slots  int  `json:"slots,omitempty"`
	OneJob bool `json:"one_job,omitempty"`
	// Reserved is the project of each job that has a place and no command.
	Reserved map[string]string `json:"reserved,omitempty"`
	// Images is the image of each place reserved for a container job.
	Images map[string]string `json:"images,omitempty"`

	// ClaudeFails is what Claude Code prints when it is tried and fails.
	ClaudeFails  string `json:"claude_fails,omitempty"`
	SignedBefore bool   `json:"signed_before,omitempty"` // before the last token

	// Fail makes a command end badly: ssh, start, cancel, scp, rsync,
	// prepare or install. The value is what it prints.
	Fail map[string]string `json:"fail,omitempty"`

	Report report.Report `json:"report"`
	// Live are the jobs that end by themselves, with how long each runs.
	Live   map[string]time.Duration `json:"live,omitempty"`
	Output map[string]string        `json:"output,omitempty"` // by job
	// Software is by extension: "" works, anything else is what its install
	// prints before failing, or before succeeding when it starts with "ok:".
	Software map[string]string `json:"software,omitempty"`
}

// Sum is how a Mac keeps its password: no file ever holds one.
func Sum(password string) string {
	s := sha256.Sum256([]byte(password))
	return hex.EncodeToString(s[:])
}

// KeyBlob is the public key a Mac at addr shows.
func KeyBlob(addr string) string {
	s := sha256.Sum256([]byte("key of " + addr))
	blob := append([]byte("\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"), s[:]...)
	return base64.StdEncoding.EncodeToString(blob)
}

// World is a folder of fake Macs.
type World struct {
	Dir  string
	self string
}

var tools = []string{"ssh", "scp", "rsync", "ssh-copy-id", "ssh-keygen", "ssh-keyscan"}

// New writes the fakes into dir. self is the program that calls Main.
func New(dir, self string) (*World, error) {
	w := &World{Dir: dir, self: self}
	remote.Ways = w
	for _, d := range []string{"bin", "macs", "busy"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	for _, t := range tools {
		// A race-built program sleeps a second at exit unless told not to.
		script := "#!/bin/sh\nGORACE=atexit_sleep_ms=0 exec " + quote(self) + " " + marker + " " + quote(dir) + " " + t + ` "$@"` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "bin", t), []byte(script), 0o700); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Path is PATH with the fakes first.
func (w *World) Path() string {
	return filepath.Join(w.Dir, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
}

func (w *World) file(addr string) string {
	return filepath.Join(w.Dir, "macs", strings.ToLower(addr)+".json")
}

// Add puts a Mac at addr, replacing one already there.
func (w *World) Add(addr string, m Mac) error {
	return w.locked(func() error { return w.save(addr, m) })
}

// Get reads the Mac at addr.
func (w *World) Get(addr string) (Mac, error) {
	var m Mac
	b, err := os.ReadFile(w.file(addr))
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

// Set changes the Mac at addr.
func (w *World) Set(addr string, change func(*Mac)) error {
	return w.locked(func() error {
		m, err := w.Get(addr)
		if err != nil {
			return err
		}
		change(&m)
		return w.save(addr, m)
	})
}

// The cables, as remote.Finder sees them: each Mac's own interface and address.
const cableAddress = "fe80::1%cable-"

func (w *World) Wired(_ context.Context, name string) []string {
	if m, err := w.Get(name); err != nil || !m.Cable || m.Down {
		return nil
	}
	return []string{cableAddress + name}
}

func (w *World) Up(iface string) bool {
	m, err := w.Get(strings.TrimPrefix(iface, "cable-"))
	return err == nil && m.Cable
}

func (w *World) WiFi(context.Context, string) bool { return true }

func (w *World) save(addr string, m Mac) error {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	tmp := w.file(addr) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, w.file(addr))
}

// locked keeps two fakes from changing files at once.
func (w *World) locked(f func() error) error {
	l, err := os.OpenFile(filepath.Join(w.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := syscall.Flock(int(l.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return f()
}

// Record, set in the environment of the fakes, makes them log each call.
const Record = "TENTACLES_FAKEMAC_RECORD"

// Calls are the lines the fakes logged: each command with its arguments and
// its environment. There are none unless Record was set: the environment of a
// person's app is not something to keep on disk.
func (w *World) Calls() []string {
	b, err := os.ReadFile(filepath.Join(w.Dir, "calls"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// Overlaps lists the Macs that were ever asked for two reports at once.
func (w *World) Overlaps() string {
	b, _ := os.ReadFile(filepath.Join(w.Dir, "overlaps"))
	return string(b)
}

// Count is how many calls contain every one of the parts.
func (w *World) Count(parts ...string) (n int) {
next:
	for _, c := range w.Calls() {
		for _, p := range parts {
			if !strings.Contains(c, p) {
				continue next
			}
		}
		n++
	}
	return n
}

func (w *World) log(name, format string, args ...any) {
	f, err := os.OpenFile(filepath.Join(w.Dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, format+"\n", args...)
}
