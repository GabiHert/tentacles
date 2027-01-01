package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const wire = "fe80::1%bridge0"

// cabled is a network with a cable that can be pulled out.
type cabled struct {
	out  atomic.Bool
	wifi bool
}

func (c *cabled) Wired(context.Context, string) []string {
	if c.out.Load() {
		return nil
	}
	return []string{wire}
}
func (c *cabled) Up(iface string) bool              { return iface == "bridge0" && !c.out.Load() }
func (c *cabled) WiFi(context.Context, string) bool { return c.wifi }

// withCable gives the fake a cable. In its scripts, $cable is set for what
// comes through it. The cable is pulled out once $FAKE/pull exists.
func withCable(t *testing.T, ssh string) (*fake, *cabled) {
	f, c := newFake(t), &cabled{wifi: true}
	Ways = c
	every := watchEvery
	watchEvery = 20 * time.Millisecond
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop); Ways, watchEvery = nil, every })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				if _, err := os.Stat(filepath.Join(f.dir, "pull")); err == nil {
					c.out.Store(true)
				}
			}
		}
	}()
	f.write("ssh.sh", throughCable+`
case "$last" in *SSH_CONNECTION*) printf 'interface: bridge0\n'; exit ;; esac
`+ssh)
	return f, c
}

const throughCable = `cable=; case "$*" in *HostName=*) cable=1 ;; esac
pull() { touch "$FAKE/pull"; exec sleep 30; }`

func usedCable(call string) bool { return strings.Contains(call, "HostName=fe80::1%%bridge0") }

func TestACableIsUsedForTheSameMac(t *testing.T) {
	f, c := withCable(t, `echo 'mode: working'`)
	r := f.client()
	var by []Connection
	r.Connected = func(c Connection) { by = append(by, c) }
	for range 2 {
		if err := r.Control(t.Context(), "status"); err != nil {
			t.Fatal(err)
		}
	}
	calls := f.calls()
	if len(calls) != 3 { // the first use asks where the cable ends, once
		t.Fatal(calls)
	}
	for _, l := range calls {
		if !usedCable(l) || !strings.Contains(l, "HostKeyAlias=office-mac.local") || !strings.Contains(l, "StrictHostKeyChecking=yes") ||
			!strings.Contains(l, "[jobs@office-mac.local]") {
			t.Error(l)
		}
	}
	c.out.Store(true)
	if err := r.Control(t.Context(), "status"); err != nil {
		t.Fatal(err)
	}
	if usedCable(f.last("ssh", "status")) || len(by) != 3 || by[0] != Cable || by[1] != Cable || by[2] != WiFi {
		t.Fatal(by, f.calls())
	}
	if f.out.String() != strings.Repeat("mode: working\n", 3) {
		t.Fatal(f.out.String())
	}
}

// Through a router, a wired Mac reaches one on Wi-Fi: that is no cable. Nor is
// an address where another key answers, which is never shown as a changed key.
func TestWhatIsNoCable(t *testing.T) {
	for name, answer := range map[string]string{
		"the other end is on Wi-Fi": `printf 'interface: en0\n\ttype: Wi-Fi\n'; exit`,
		"another key":               says(255, "Host key verification failed."),
		"an odd answer":             `echo hello; exit`,
		"no interface":              `echo 'interface: '; exit`,
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := withCable(t, "")
			f.write("ssh.sh", throughCable+`
case "$last" in *SSH_CONNECTION*) `+answer+` ;; esac
[ "$cable" ] && exit 9
echo '{"version":"v1"}'`)
			by := Connection("")
			r := f.client()
			r.Connected = func(c Connection) { by = c }
			if _, err := r.Report(t.Context()); err != nil || by != WiFi {
				t.Fatal(err, by, f.calls())
			}
		})
	}
}

// The key is checked every time, also for an address that was right before. A
// command refused that way never ran, so it goes the usual way.
func TestAnotherMacAtTheSameAddress(t *testing.T) {
	f, _ := withCable(t, `[ -f "$FAKE/swapped" ] && [ "$cable" ] && { echo 'Host key verification failed.' >&2; exit 255; }
echo '{"type":"result"}'`)
	r := f.client()
	if err := r.Claude(t.Context(), []string{"hi"}); err != nil {
		t.Fatal(err)
	}
	f.write("swapped", "")
	if err := r.Claude(t.Context(), []string{"hi"}); err != nil || usedCable(f.last("ssh", "claude -p")) {
		t.Fatal(err, f.calls())
	}
	if _, known := (route{"office-mac.local", wire}).recall(); known {
		t.Fatal("still remembered")
	}
}

// A USB-C cable makes an interface whose name changes with every plug.
func TestAUSBCable(t *testing.T) {
	for _, iface := range []string{"en90", "en91"} {
		f := newFake(t)
		Ways = plugged(iface)
		t.Cleanup(func() { Ways = nil })
		f.write("ssh.sh", `case "$last" in *SSH_CONNECTION*) printf 'interface: en3\n\ttype: USB Ethernet\n'; exit ;; esac
echo '{"version":"v1"}'`)
		r, by := f.client(), Connection("")
		r.Connected = func(c Connection) { by = c }
		if _, err := r.Report(t.Context()); err != nil || by != Cable {
			t.Fatal(err, by, f.calls())
		}
		if l := f.last("ssh", "report"); !strings.Contains(l, "HostName=fe80::1%%"+iface) || !strings.Contains(l, "HostKeyAlias=office-mac.local") {
			t.Fatal(l)
		}
	}
}

type plugged string

func (p plugged) Wired(context.Context, string) []string { return []string{"fe80::1%" + string(p)} }
func (p plugged) Up(iface string) bool                   { return iface == string(p) }
func (p plugged) WiFi(context.Context, string) bool      { return true }

func TestPulledOutDuringTheCopy(t *testing.T) {
	f, _ := withCable(t, newMac(`{"name":"my-project-1","state":"running"}`))
	f.write("rsync.sh", throughCable+`
[ "$cable" ] && pull
exit 0`)
	r := f.client()
	r.Dir = project(t)
	got, err := r.QueueJob(t.Context(), []string{"true"})
	if err != nil || got.Name != "my-project-1" {
		t.Fatal(got, err)
	}
	var copies, queued, forgotten int
	for _, l := range f.calls() {
		switch {
		case strings.HasPrefix(l, "rsync "):
			copies++
		case strings.Contains(l, "job queue"):
			queued++
		case strings.Contains(l, "job forget"):
			forgotten++
		}
	}
	if copies != 2 || queued != 1 || forgotten != 0 || usedCable(f.last("rsync", "")) {
		t.Fatal(copies, queued, forgotten, f.calls())
	}
}

// The answer to "job queue" is lost, whether or not the job got in line. Either
// way there is one job.
func TestPulledOutWhileTheJobGetsInLine(t *testing.T) {
	for name, arrived := range map[string]string{"before": "", "after": `echo job >>"$FAKE/line"; `} {
		for how, cut := range map[string]string{"noticed here": "pull", "noticed by ssh": says(255, "client_loop: send disconnect: Broken pipe")} {
			t.Run(name+", "+how, func(t *testing.T) {
				f, _ := withCable(t, `case "$last" in
*"job queue"*)
	[ "$cable" ] && { `+arrived+cut+`; }
	[ -f "$FAKE/line" ] && { echo 'tentacles: the job is already in line' >&2; exit 1; }
	echo job >>"$FAKE/line" ;;
*" report") echo '{"jobs":[{"name":"my-project-1","state":"waiting","why":"no room"}]}'; exit ;;
esac
`+newMac(`{"name":"my-project-1","state":"waiting","why":"no room"}`))
				r := f.client()
				r.Dir = project(t)
				got, err := r.QueueJob(t.Context(), []string{"true"})
				if err != nil || got.Name != "my-project-1" || got.State != "waiting" || got.Why != "no room" {
					t.Fatal(got, err, f.calls())
				}
				if f.read("line") != "job\n" || f.last("ssh", "job forget") != "" {
					t.Fatal(f.read("line"), f.calls())
				}
			})
		}
	}
}

func TestPulledOutWhileFollowing(t *testing.T) {
	f, _ := withCable(t, `case "$last" in
*" report") echo '{"jobs":[{"name":"p-2","state":"waiting"},{"name":"p-1","state":"running","started":"2026-01-02T03:04:05Z"}]}'; exit ;;
esac
printf 'one\ntw'
[ "$cable" ] && { sleep 0.2; pull; }
printf 'o\nthree\n'`)
	r := f.client()
	if err := r.Logs(t.Context(), "", 0, true); err != nil {
		t.Fatal(err)
	}
	if got := f.out.String(); got != "one\ntwo\nthree\n" {
		t.Fatalf("%q", got)
	}
	if l := f.last("ssh", "job logs"); usedCable(l) || !strings.Contains(l, "'p-1'") {
		t.Fatal(l)
	}
}

// What could do something twice is not run again: the person is told.
func TestPulledOutDuringWhatRunsOnce(t *testing.T) {
	f, _ := withCable(t, `[ "$cable" ] && pull`)
	if err := f.client().Claude(t.Context(), []string{"hi"}); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(f.calls(), "\n"), "claude -p"); n != 1 {
		t.Fatal(n)
	}
}

// A password goes where it went before there were cables.
func TestThePasswordTakesTheUsualWay(t *testing.T) {
	f, _ := withCable(t, "")
	f.write("ssh.sh", throughCable+`
case "$last" in *SSH_CONNECTION*) printf 'interface: bridge0\n'; exit ;; *sudo*) cat >/dev/null; exit 0 ;; esac`)
	if err := f.client().Deploy(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !usedCable(f.last("scp", "")) || f.last("ssh", "sudo") == "" || usedCable(f.last("ssh", "sudo")) {
		t.Fatal(f.calls())
	}
}

// The script itself, as the other Mac runs it. A Thunderbolt bridge has no type
// to print, which is no failure.
func TestWhereACableEnds(t *testing.T) {
	for _, iface := range []string{"bridge0", "lo0"} {
		for _, shell := range []string{"/bin/sh", "/bin/zsh"} {
			c := exec.Command(shell, "-c", farEnd)
			c.Env = append(os.Environ(), "SSH_CONNECTION=fe80::2%en0 50000 fe80::1%"+iface+" 22")
			out, err := c.Output()
			if err != nil || !strings.HasPrefix(string(out), "interface: "+iface+"\n") || strings.Contains(string(out), "Wi-Fi") {
				t.Errorf("%s: %q, %v", shell, out, err)
			}
		}
	}
}

func TestResuming(t *testing.T) {
	var b strings.Builder
	o := &resuming{w: &b}
	for _, run := range [][]string{{"ab"}, {"a", "bc"}, {"abcd"}, {"abcde"}} {
		o.restart()
		for _, s := range run {
			if n, err := o.Write([]byte(s)); n != len(s) || err != nil {
				t.Fatal(n, err)
			}
		}
	}
	if b.String() != "abcde" {
		t.Fatal(b.String())
	}
}
