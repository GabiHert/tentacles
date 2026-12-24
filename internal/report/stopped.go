package report

// Whether the software of the extensions is up, as far as their running()
// says. Such a script is the owner's or the person's own, so report gives it
// no way to fail or hang the report.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"
)

const (
	runningLimit = 2 * time.Second // for all of them together
	maxScript    = 1 << 20
	// stoppedCode is the only answer that means stopped: a script that does
	// not load or exits by itself says nothing. unsureCode is for a running()
	// whose command was killed, which shows as a status of 129 to 159.
	stoppedCode   = 100
	unsureCode    = 101
	runningScript = `. "$1" || exit 2
if (running); then exit 0; else s=$?; [ $s -gt 128 ] && [ $s -lt 160 ] && exit 101; exit 100; fi`
)

type answer int

const (
	nothing answer = iota // up, or a script that cannot be asked
	down
	unsure // did not answer in time, or was killed
)

var hasRunning = regexp.MustCompile(`(?m)^running\(\)`)

// stopped lists the extensions of dir whose running() fails, and those that
// could not tell, in the order of names. Each runs at once, in a process of
// its own.
func stopped(home, dir string, names []string) (down_, unsure_ []string) {
	ctx, cancel := context.WithTimeout(context.Background(), runningLimit)
	defer cancel()
	is := make([]answer, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() { is[i] = ask(ctx, home, filepath.Join(dir, name+".sh")) })
	}
	wg.Wait()
	down_, unsure_ = []string{}, []string{}
	for i, name := range names {
		switch is[i] {
		case down:
			down_ = append(down_, name)
		case unsure:
			unsure_ = append(unsure_, name)
		}
	}
	return down_, unsure_
}

func ask(ctx context.Context, home, script string) answer {
	// Reading a pipe would wait for a writer.
	if fi, err := os.Stat(script); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxScript {
		return nothing
	}
	b, err := os.ReadFile(script)
	if err != nil || !hasRunning.Match(b) {
		return nothing
	}
	// No input or output: nothing it leaves behind holds the report, or the
	// SSH session, open.
	c := exec.Command("/bin/sh", "-c", runningScript, "sh", script)
	c.Dir = filepath.Dir(script)
	// SSH commands get a bare PATH; these are where installers put things.
	c.Env = append(os.Environ(), "HOME="+home,
		"PATH="+filepath.Join(home, ".local", "bin")+":/opt/homebrew/bin:/usr/local/bin:"+os.Getenv("PATH"))
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if c.Start() != nil {
		return unsure
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	// The whole group, however it ends, so that what it started goes too:
	// report runs every few seconds on someone else's Mac.
	defer syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nothing
		}
		switch exit.ExitCode() {
		case stoppedCode:
			return down
		case unsureCode, -1: // -1 is killed by a signal
			return unsure
		}
		return nothing
	case <-ctx.Done():
		return unsure // not waited for
	}
}
