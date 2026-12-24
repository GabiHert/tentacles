package desktop

import (
	"context"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
	"tentacles/internal/remote"
	"tentacles/internal/report"
)

func TestModes(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	change := func(alias string, f func(*fakemac.Mac)) {
		mac := pretend()
		f(&mac)
		r.add(alias, mac)
	}
	change("asleep", func(m *fakemac.Mac) { m.Down = true })
	change("changed", func(m *fakemac.Mac) { m.KeyChanged = true })
	change("old", func(m *fakemac.Mac) { m.TooOld = true })
	change("bare", func(m *fakemac.Mac) { m.NotInstalled = true })
	change("guardless", func(m *fakemac.Mac) { m.Report.Status, m.Report.StatusError = nil, "no daemon" })
	change("stopped", func(m *fakemac.Mac) { m.Report.Status.Mode, m.Report.Status.LidClosed = "stopped", false })
	r.start()

	for alias, mode := range map[string]string{
		"office": "working", "asleep": "noanswer", "changed": "keychanged", "old": "outdated",
		"bare": "unprotected", "guardless": "unprotected", "stopped": "stopped",
	} {
		r.mode(alias, mode)
	}
	s := r.s.State()
	o := find(s, "office")
	if o.User != "jobs" || o.Address != "office-mac.local" || !o.Default || !o.LidClosed || !o.OnCharger ||
		o.LastSeen == nil || o.Version != "0.5.0" || o.VersionState != "current" || o.Stats == nil || o.Stats.Cores != 8 ||
		o.Stats.CPUHistory == nil || o.Jobs == nil || len(o.Extensions) != 3 {
		t.Errorf("office: %+v", o)
	}
	if a := find(s, "asleep"); a.LastSeen != nil || a.Stats != nil || a.VersionState != "unknown" || a.Jobs == nil {
		t.Errorf("asleep: %+v", a)
	}
	if old := find(s, "old"); old.VersionState != "old" {
		t.Errorf("old: %+v", old)
	}
	if s.App.Version != "0.5.0" || s.Claude.Desktop != "off" || s.Claude.Config != "{config}" || s.Offline || s.Show.View != "mac" {
		t.Errorf("%+v", s)
	}
}

func TestJobsAndFolders(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	start := time.Now().Add(-time.Hour)
	mac.Report.Jobs = []report.Job{
		{Name: "my-project-2", Project: "my-project", Command: []string{"sh", "-c", "npm ci && npm test"}, State: "running", Started: start},
		{Name: "api-1", Project: "api", Command: []string{"go", "test"}, State: "interrupted", Cause: "lid", Started: start, Ended: start.Add(time.Minute)},
	}
	mac.Report.Jobs = append(mac.Report.Jobs, report.Job{Name: "api-0", Project: "api", Command: []string{"make"}, State: "interrupted", Started: start})
	r.add("office", mac)
	dir := r.home + "/.config/tentacles"
	os.WriteFile(dir+"/projects.json", []byte(`{"my-project":"`+r.home+`/Code/my-project"}`), 0o600)
	r.start()
	got := r.mode("office", "working").Jobs
	if len(got) != 3 || got[2].Ended != nil || got[2].Cause != "" || got[0].Command != "npm ci && npm test" || got[0].Folder != "~/Code/my-project" || got[0].Ended != nil ||
		got[1].Command != "go test" || got[1].Folder != "" || got[1].Cause != "lid" || got[1].Ended == nil {
		t.Errorf("%+v", got)
	}
}

// A poll that was given up says nothing about the Mac; one that ran out of
// time does.
func TestGivenUpOrTimedOut(t *testing.T) {
	r := newRig(t)
	s := r.start()
	for err, want := range map[error]string{context.Canceled: "working", context.DeadlineExceeded: "noanswer", remote.ErrNoAnswer: "noanswer"} {
		mac := &machine{alias: "office", last: Mac{Mode: "working"}}
		s.mu.Lock()
		s.heard(mac, nil, nil, err)
		s.mu.Unlock()
		if mac.last.Mode != want {
			t.Errorf("%v: %s, want %s", err, mac.last.Mode, want)
		}
	}
	if reportLimit != 12*time.Second {
		t.Errorf("a report may take %v", reportLimit)
	}
}

// One Mac that takes long does not hold back the others, and is never asked
// twice at once.
func TestASlowMacBlocksNothing(t *testing.T) {
	r := newRig(t)
	slow := pretend()
	slow.DelayMS = 3000
	r.add("slow", slow)
	r.add("office", pretend())
	r.show(true)
	r.start()
	r.mode("office", "working")
	if got := find(r.s.State(), "slow").Mode; got != "checking" {
		t.Errorf("slow is %s", got)
	}
	// Many rounds go by for office while slow is still asked once.
	for range 5 {
		before := find(r.s.State(), "office").LastSeen
		r.advance(6 * time.Second)
		r.waitMac("office", "asked again", func(m Mac) bool { return m.LastSeen.After(before.Add(5 * time.Second)) })
	}
	if n := r.w.Count("ssh", "slow-mac.local", "tentacles report"); n > 2 {
		t.Errorf("slow was asked %d times", n)
	}
	if o := r.w.Overlaps(); o != "" {
		t.Errorf("two reports at once: %s", o)
	}
}

func TestPollsEveryFiveOrThirtySeconds(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start()
	r.mode("office", "working")
	asked := func() int { return r.w.Count("ssh", "tentacles report") }
	// quiet waits long enough for a poll that was due to have run.
	quiet := func() { time.Sleep(400 * time.Millisecond) }
	expect := func(what string, more int, advance time.Duration) {
		t.Helper()
		before := asked()
		r.advance(advance)
		for end := time.Now().Add(20 * time.Second); asked() < before+more && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		quiet()
		if got := asked() - before; got != more {
			t.Errorf("%s: %d polls, want %d", what, got, more)
		}
	}
	quiet()
	expect("hidden, 10 s", 0, 10*time.Second)
	expect("hidden, 31 s", 1, 21*time.Second)
	r.show(true)
	quiet()
	expect("visible, 6 s", 1, 6*time.Second)
	expect("visible, 2 s", 0, 2*time.Second)
}

func TestCheckingOnlyAtFirstAndAfterTryAgain(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Down = true
	r.add("office", mac)
	r.start()
	r.mode("office", "noanswer")
	r.set("office", func(m *fakemac.Mac) { m.Down, m.DelayMS = false, 500 })
	done := make(chan *Error)
	go func() { done <- r.call("refresh", m{"mac": "office"}, nil) }()
	r.mode("office", "checking")
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if got := find(r.s.State(), "office").Mode; got != "working" {
		t.Errorf("after refresh: %s", got)
	}
	r.must("refresh", m{}, nil)
}

// The command changes the same list.
func TestTheListIsReadAgain(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start()
	r.mode("office", "working")
	r.add("studio", pretend())
	r.mode("studio", "working")
	r.list(func(l *macs.List) error { return l.Use("studio") })
	r.waitMac("studio", "default", func(m Mac) bool { return m.Default })
	r.list(func(l *macs.List) error { return l.Remove("office") })
	r.wait("office gone", func(s State) bool { return len(s.Macs) == 1 })

	// A list that cannot be read keeps what was known.
	p, _ := macs.DefaultPath()
	os.WriteFile(p, []byte("{"), 0o644)
	time.Sleep(100 * time.Millisecond)
	if len(r.s.State().Macs) != 1 {
		t.Error("the Macs are gone")
	}
}

func TestAMacRemovedWhileItIsAsked(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.DelayMS = 2000
	r.add("office", mac)
	r.start()
	for end := time.Now().Add(20 * time.Second); r.w.Count("ssh", "tentacles report") == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	r.must("removeMac", m{"mac": "office"}, nil)
	time.Sleep(2500 * time.Millisecond)
	if s := r.s.State(); len(s.Macs) != 0 {
		t.Errorf("it came back: %+v", s.Macs)
	}
	p, _ := macs.DefaultPath()
	if l, _ := macs.Load(p); len(l.Macs) != 0 {
		t.Errorf("still on the list: %v", l.Macs)
	}
}

func TestCloseReleasesEverything(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.DelayMS = 60000
	r.add("office", mac)
	before := runtime.NumGoroutine()
	r.start()
	rev := r.s.State().Rev

	answered := make(chan int)
	since := itoa(rev)
	go func() {
		w := httptest.NewRecorder()
		r.s.Handler().ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", "/api/state?since="+since, nil))
		answered <- w.Code
	}()
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	r.s.Close()
	r.s.Close()
	if d := time.Since(start); d > 15*time.Second {
		t.Errorf("Close took %v", d)
	}
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("the long poll was not released")
	}
	if e := r.call("refresh", m{}, nil); e == nil {
		t.Error("an action ran after Close")
	}
	for end := time.Now().Add(10 * time.Second); runtime.NumGoroutine() > before && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		buf := make([]byte, 1<<16)
		t.Errorf("%d goroutines left, %d before:\n%s", n, before, buf[:runtime.Stack(buf, true)])
	}
}

func TestStateWaitsForANewerRevision(t *testing.T) {
	r := newRig(t)
	r.start(func(d *Deps) { d.Wait = 300 * time.Millisecond })
	rev := r.s.State().Rev
	get := func(since int64) (time.Duration, string) {
		w := httptest.NewRecorder()
		start := time.Now()
		r.s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/state?since="+itoa(since), nil))
		return time.Since(start), w.Body.String()
	}
	if d, body := get(-1); d > 200*time.Millisecond || !strings.Contains(body, `"macs":[]`) {
		t.Errorf("first: %v %s", d, body)
	}
	// Claude's states are read on the first tick; wait for quiet.
	time.Sleep(100 * time.Millisecond)
	rev = r.s.State().Rev
	if d, _ := get(rev); d < 250*time.Millisecond {
		t.Errorf("answered after %v with nothing new", d)
	}
	go func() { time.Sleep(50 * time.Millisecond); r.add("office", pretend()) }()
	if _, body := get(rev); !strings.Contains(body, "office") {
		t.Errorf("no change: %s", body)
	}
}

// Who waits for a Mac is released when it leaves the list, also while the poll
// waits its turn.
func TestARefreshOfARemovedMacReturns(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	s := r.start()
	r.mode("office", "working")
	mac, err := s.machine("office")
	if err != nil {
		t.Fatal(err)
	}
	release, err := mac.hold(context.Background()) // a command is talking to it
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	done := make(chan *Error)
	go func() { done <- r.call("refresh", m{}, nil) }()
	time.Sleep(200 * time.Millisecond)
	r.list(func(l *macs.List) error { return l.Remove("office") })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("refresh still waits")
		s.Close()
		<-done
	}
}

// Asking the menu bar whether it is visible goes to the main thread, and the
// main thread may at that moment be asking the service something, or closing
// it.
func TestAVisibleThatWaitsForTheMainThreadBlocksNothing(t *testing.T) {
	r := newRig(t)
	asked, main := make(chan struct{}, 1), make(chan struct{})
	s := r.start(func(d *Deps) {
		d.Visible = func() bool {
			select {
			case asked <- struct{}{}:
			default:
			}
			<-main
			return false
		}
	})
	defer close(main)
	<-asked
	done := make(chan struct{})
	go func() {
		s.Shown()
		s.State()
		s.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock")
	}
}
