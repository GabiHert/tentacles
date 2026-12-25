package main

// The job commands as the other Mac runs them: this binary is the command,
// the supervisors and the dispatcher, and the guard is a stand-in.

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"tentacles/internal/ctl"
	"tentacles/internal/daemon"
	"tentacles/internal/policy"
	"tentacles/internal/report"
)

// guard answers "working", or "stopped" while a file says so.
type guard struct{ stopped string }

func (g guard) Status() (daemon.Status, error) {
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(g.stopped), "says")); err == nil {
		return daemon.Status{Mode: policy.Mode(b)}, nil
	}
	if _, err := os.Stat(g.stopped); err == nil {
		return daemon.Status{Mode: policy.Stopped}, nil
	}
	return daemon.Status{Mode: policy.Working}, nil
}
func (g guard) On() (daemon.Status, error)         { return g.Status() }
func (g guard) Off() (daemon.Status, error)        { return g.Status() }
func (g guard) OnIfClosed() (daemon.Status, error) { return g.Status() }

type borrowed struct {
	t            *testing.T
	home, socket string
}

func borrowedMac(t *testing.T) borrowed {
	dir, err := os.MkdirTemp("/tmp", "tentacles") // socket paths have a short limit
	if err != nil {
		t.Fatal(err)
	}
	b := borrowed{t: t, home: filepath.Join(dir, "home"), socket: filepath.Join(dir, "s")}
	os.Mkdir(b.home, 0o700)
	l, err := ctl.Listen(b.socket, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	go ctl.Serve(l, guard{filepath.Join(b.home, "stopped")})
	t.Cleanup(func() {
		out, _, _ := b.run("job", "list")
		for line := range strings.Lines(out) {
			if f := strings.Fields(line); len(f) > 1 && (f[1] == "running" || strings.HasPrefix(f[1], "waiting")) {
				b.run("job", "cancel", f[0])
			}
		}
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			pid, _ := os.ReadFile(filepath.Join(b.home, ".tentacles", "dispatcher"))
			if n, _ := strconv.Atoi(strings.TrimSpace(string(pid))); n == 0 || syscall.Kill(n, 0) != nil {
				break
			}
		}
		l.Close()
		os.RemoveAll(dir)
	})
	return b
}

func (b borrowed) run(args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	c := exec.Command(os.Args[0], args...)
	c.Env = append(os.Environ(), "TENTACLES_HOME="+b.home, "HOME="+b.home, "TEST_GUARD="+b.socket, "GORACE=atexit_sleep_ms=0")
	c.Stdout, c.Stderr = &out, &errOut
	err = c.Run()
	return out.String(), errOut.String(), err
}

func (b borrowed) must(args ...string) string {
	b.t.Helper()
	out, errOut, err := b.run(args...)
	if err != nil {
		b.t.Fatal(args, err, errOut)
	}
	return out
}

func (b borrowed) until(what string, ok func() bool) {
	b.t.Helper()
	for end := time.Now().Add(60 * time.Second); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			b.t.Fatal("never: ", what, "\n", b.must("job", "list"))
		}
	}
}

// An older command on this Mac: ready, rsync, start. It works as it did, and
// is refused while any job lives.
func TestAnOlderCommandWithThisMac(t *testing.T) {
	b := borrowedMac(t)
	b.must("job", "ready", "p")
	os.WriteFile(filepath.Join(b.home, ".tentacles", "projects", "p", "in"), []byte("sent\n"), 0o644)
	name := strings.TrimSpace(b.must("job", "start", "p", "sh", "-c", "cat in; sleep 2"))
	for _, args := range [][]string{{"job", "ready", "q"}, {"job", "start", "p", "true"}} {
		if _, errOut, err := b.run(args...); err == nil || !strings.HasPrefix(errOut, "tentacles: a job is already running: "+name) {
			t.Fatal(args, err, errOut)
		}
	}
	if got := b.must("job", "logs", "--tail=0", "--follow=true", "--", name); got != "sent\n" {
		t.Fatalf("%q", got)
	}
	b.until("it ends", func() bool { return strings.Contains(b.must("job", "list"), "succeeded") })
}

func TestReserveQueueAndFolder(t *testing.T) {
	b := borrowedMac(t)
	var r report.Reservation
	if err := json.Unmarshal([]byte(b.must("job", "reserve", "p")), &r); err != nil || r.Folder != ".tentacles/projects/p" {
		t.Fatal(r, err)
	}
	// Stopped while the files arrive: the job waits, and goes on by itself.
	os.WriteFile(filepath.Join(b.home, "stopped"), nil, 0o600)
	if _, errOut, err := b.run("job", "reserve", "q"); err == nil || !strings.Contains(errOut, "the Mac is stopped") {
		t.Fatal("took a job while stopped", err, errOut)
	}
	var q report.Queued
	if err := json.Unmarshal([]byte(b.must("job", "queue", "--memory=0.1", "--", r.Name, "sh", "-c", "echo made >out")), &q); err != nil {
		t.Fatal(err)
	}
	if q.Name != r.Name || q.State != "waiting" || q.Why != "the Mac is stopped, or its guard does not answer" {
		t.Fatalf("%+v", q)
	}
	var rep report.Report
	if err := json.Unmarshal([]byte(b.must("report")), &rep); err != nil || rep.Jobs[0].State != "waiting" || rep.Jobs[0].Why != q.Why {
		t.Fatal(rep.Jobs, err)
	}
	os.Remove(filepath.Join(b.home, "stopped"))
	b.until("it runs by itself", func() bool { return strings.Contains(b.must("job", "list"), "succeeded") })
	var f report.Folder
	if err := json.Unmarshal([]byte(b.must("job", "folder", "--job="+r.Name, "p")), &f); err != nil || f.Job != r.Name {
		t.Fatal(f, err)
	}
	if out, _ := os.ReadFile(filepath.Join(b.home, f.Folder, "out")); string(out) != "made\n" {
		t.Fatal(f.Folder, string(out))
	}
}

// Asking for more than the Mac has is refused before a place is taken.
func TestTooMuchMemoryIsRefusedAtReserve(t *testing.T) {
	b := borrowedMac(t)
	_, errOut, err := b.run("job", "reserve", "--memory=100000", "p")
	if err == nil || !strings.Contains(errOut, "of memory for jobs") {
		t.Fatal(err, errOut)
	}
	if out := b.must("job", "list"); strings.Count(out, "\n") != 1 {
		t.Fatal("a place was taken:\n" + out)
	}
}

// container puts a fake extension and a fake docker on that Mac.
func (b borrowed) container() {
	b.t.Helper()
	docker := filepath.Join(b.home, "docker")
	extensions := filepath.Join(b.home, ".tentacles", "extensions")
	os.MkdirAll(extensions, 0o700)
	for path, text := range map[string]string{
		docker: `#!/bin/sh
case "$1" in
info) echo '4294967296 4' ;;
run) for a; do case "$a" in tentacles.queue=*) echo "${a#*=}" >"$0.label" ;; esac; done; echo 0123456789ab ;;
logs) echo from the container ;;
inspect) echo "exited|0|false|10|$(cat "$0.label")" ;;
esac
`,
		filepath.Join(extensions, "boxes.sh"): "containers() { echo '" + docker + "'; }\ncheck() { :; }\ninstall() { :; }\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			b.t.Fatal(err)
		}
	}
}

func TestAContainerJobThroughTheCommand(t *testing.T) {
	b := borrowedMac(t)
	_, errOut, err := b.run("job", "reserve", "--image=alpine", "--containers=orbstack", "p")
	if err == nil || !strings.Contains(errOut, "tentacles extend orbstack adds one") {
		t.Fatal(err, errOut)
	}
	b.container()
	var r report.Reservation
	if err := json.Unmarshal([]byte(b.must("job", "reserve", "--image=alpine", "--containers=orbstack", "p")), &r); err != nil {
		t.Fatal(r, err)
	}
	var q report.Queued
	out := b.must("job", "queue", "--memory=0.5", "--keep", "--wait", "--", r.Name, "echo", "hi")
	if err := json.Unmarshal([]byte(out), &q); err != nil || q.Name != r.Name {
		t.Fatal(out, err)
	}
	b.until("it ends", func() bool { return strings.Contains(b.must("job", "list"), "succeeded") })
	if list := b.must("job", "list"); !strings.Contains(list, "IMAGE") || !strings.Contains(list, "alpine") {
		t.Error(list)
	}
	if got := b.must("job", "logs", r.Name); !strings.Contains(got, "from the container") {
		t.Errorf("%q", got)
	}
	var rep report.Report
	if err := json.Unmarshal([]byte(b.must("report")), &rep); err != nil {
		t.Fatal(err)
	}
	if j := rep.Jobs[0]; j.Image != "alpine" || !j.Keep || j.MemoryGB != 0.5 {
		t.Fatalf("%+v", j)
	}
}

// The guard of 0.2.0 names its modes in Portuguese. It stays in place until
// the other Mac is updated, and can be tried beside it.
func TestAGuardFromBeforeEnglishIsUnderstood(t *testing.T) {
	for mode, ok := range map[policy.Mode]bool{"trabalhando": true, "manutenção": true, "parado": false, "": false} {
		b := borrowedMac(t)
		os.WriteFile(filepath.Join(b.home, "says"), []byte(mode), 0o600)
		_, errOut, err := b.run("job", "allowed")
		if (err == nil) != ok {
			t.Errorf("%q: %v %s", mode, err, errOut)
		}
	}
}
