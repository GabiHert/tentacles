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
	// not load, exits by itself or is killed says nothing.
	stoppedCode   = 100
	runningScript = `. "$1" || exit 2; if (running); then exit 0; fi; exit 100`
)

var hasRunning = regexp.MustCompile(`(?m)^running\(\)`)

// stopped lists the extensions of dir whose running() fails, in the order of
// names. Each runs at once, in a process of its own.
func stopped(home, dir string, names []string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), runningLimit)
	defer cancel()
	is := make([]bool, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() { is[i] = isStopped(ctx, home, filepath.Join(dir, name+".sh")) })
	}
	wg.Wait()
	out := []string{}
	for i, name := range names {
		if is[i] {
			out = append(out, name)
		}
	}
	return out
}

func isStopped(ctx context.Context, home, script string) bool {
	// Reading a pipe would wait for a writer.
	if fi, err := os.Stat(script); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxScript {
		return false
	}
	b, err := os.ReadFile(script)
	if err != nil || !hasRunning.Match(b) {
		return false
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
		return false
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		return errors.As(err, &exit) && exit.ExitCode() == stoppedCode
	case <-ctx.Done():
		// The whole group, so that what it started goes too. Not waited for.
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		return false
	}
}
