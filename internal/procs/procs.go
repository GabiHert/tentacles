// Package procs finds and kills the job user's processes.
package procs

import (
	"strings"
	"time"
)

type Proc struct {
	PID, PPID int
	Start     time.Time
	Path      string // executable path given to exec
}

const (
	sshSession  = "/usr/libexec/sshd-session"
	loginWindow = "/System/Library/CoreServices/loginwindow.app/Contents/MacOS/loginwindow"
	// sshGrace gives a command that just arrived over SSH time to become
	// "tentacles" before the shell that starts it can be killed.
	sshGrace = 3 * time.Second
)

// Victims returns the processes to kill. It spares the SSH connection, the
// tentacles command (self) with the shells above it, and small macOS helpers
// that launchd would restart at once.
func Victims(all []Proc, self string, now time.Time) []Proc {
	byPID := make(map[int]Proc, len(all))
	for _, p := range all {
		byPID[p.PID] = p
	}
	spared := map[int]bool{}
	for _, p := range all {
		if p.Path != self {
			continue
		}
		for q, ok := p, true; ok && !spared[q.PID]; q, ok = byPID[q.PPID] {
			spared[q.PID] = true
		}
	}
	var out []Proc
	for _, p := range all {
		if spared[p.PID] || systemHelper(p.Path) {
			continue
		}
		if byPID[p.PPID].Path == sshSession && now.Sub(p.Start) < sshGrace {
			continue
		}
		out = append(out, p)
	}
	return out
}

func systemHelper(path string) bool {
	// Killing loginwindow ends the user's own screen session; the
	// Virtualization service holds a VM's memory.
	if path == loginWindow || strings.Contains(path, "com.apple.Virtualization") {
		return false
	}
	for _, dir := range []string{"/System/", "/Library/Apple/", "/usr/libexec/", "/usr/sbin/"} {
		if strings.HasPrefix(path, dir) {
			return true
		}
	}
	return false
}
