package remote

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// What can go wrong with a borrowed Mac. Test for them with errors.Is; the
// *Error around them says more.
var (
	ErrNoAnswer     = errors.New("the connection failed or dropped: the Mac may be asleep or off the network")
	ErrKeyChanged   = errors.New("the SSH key of that Mac is not the one this Mac trusts")
	ErrTooOld       = errors.New("tentacles on that Mac is too old to report: run tentacles deploy")
	ErrNotInstalled = errors.New("tentacles is not installed on that Mac")
	ErrLidOpen      = errors.New("the lid of that Mac may be open")
	ErrBusy         = errors.New("a job is already running on that Mac")
	ErrBlocked      = errors.New("that Mac cannot take jobs now")
	ErrKeyOnly      = errors.New("that Mac answered, but it only lets in keys it already knows")
	ErrPassword     = errors.New("wrong password")
	ErrNotAdmin     = errors.New("that user is not an administrator of the Mac")
	ErrMissingPath  = errors.New("there is no such file or folder on that Mac")
	ErrBadToken     = errors.New("Claude refused that token")
)

// Error is a failure on, or on the way to, the other Mac.
type Error struct {
	Kind   error  // one of the above, or nil
	Detail string // the last line it printed
	text   string
	code   int  // its exit code, or 0
	cable  bool // the cable failed in the middle, and it was not run again
}

func (e *Error) Error() string { return e.text }
func (e *Error) Unwrap() error { return e.Kind }

func failure(kind error, detail string) *Error {
	return &Error{Kind: kind, Detail: detail, text: kind.Error()}
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSpace(s[strings.LastIndexByte(s, '\n')+1:])
}

func has(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func keyChanged(stderr string) bool {
	return has(stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED", "Host key verification failed")
}

// noConnection tells what ssh says when it never got there or was cut off.
func noConnection(stderr string) bool {
	return has(stderr, "ssh: connect to host", "ssh: Could not resolve", "Connection closed by", "Connection reset",
		"Connection timed out", "Permission denied (publickey")
}

// classify explains how an ssh command ended. stderr may be empty when it
// went straight to the terminal.
func classify(err error, stderr string) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	e := &Error{Detail: lastLine(stderr), code: exit.ExitCode(),
		text: fmt.Sprintf("the command failed on the other Mac (exit code %d)", exit.ExitCode())}
	switch {
	case exit.ExitCode() == 255:
		e.Kind, e.text = ErrNoAnswer, ErrNoAnswer.Error()
		if keyChanged(stderr) {
			e.Kind = ErrKeyChanged
		}
	case exit.ExitCode() == 127:
		e.Kind = ErrNotInstalled
	case has(stderr, "a job is already running"):
		e.Kind = ErrBusy
	case has(stderr, "the Mac is stopped", "the daemon did not answer", "the daemon is not running"):
		e.Kind = ErrBlocked
	}
	return e
}

func explain(err error) error { return classify(err, "") }

// copyError explains how rsync or scp ended.
func copyError(err error, stderr string) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	e := &Error{Detail: lastLine(stderr), text: err.Error()}
	switch {
	case keyChanged(stderr):
		e.Kind = ErrKeyChanged
	case exit.ExitCode() == 255 || noConnection(stderr):
		e.Kind = ErrNoAnswer
	case has(stderr, "No such file"):
		e.Kind = ErrMissingPath
	case has(stderr, "connection unexpectedly closed"):
		e.Kind = ErrNoAnswer
	}
	return e
}
