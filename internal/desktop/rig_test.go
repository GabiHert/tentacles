package desktop

// The service against fake Macs. No test here reaches a Mac, the real home
// folder or anything of macOS.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
	"tentacles/internal/remote"
	"tentacles/internal/report"
)

// The test binary doubles as the fakes and as the askpass helper.
func TestMain(m *testing.M) {
	fakemac.Main()
	if s := os.Getenv("TENTACLES_ASKPASS"); s != "" {
		if err := remote.AskPass(s, strings.Join(os.Args[1:], " "), os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

const password = `Zq7 it's "$HOME" pass\word`

type rig struct {
	t    *testing.T
	w    *fakemac.World
	home string
	s    *Service

	mu       sync.Mutex
	logged   bytes.Buffer
	states   bytes.Buffer // every answer of the service
	notes    []Notification
	icons    []Icon
	visible  bool
	skew     time.Duration
	login    bool
	logins   int
	opened   []string
	revealed []string
	copied   string
	windows  int
	hidden   int
	height   int
	update   *fakeUpdater
	claude   *fakeClaude
}

func (r *rig) now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().Add(r.skew)
}

func (r *rig) do(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
}

func (r *rig) advance(d time.Duration) { r.do(func() { r.skew += d }) }
func (r *rig) show(v bool)             { r.do(func() { r.visible = v }) }

func newRig(t *testing.T) *rig {
	r := &rig{t: t, home: t.TempDir(), update: &fakeUpdater{}, claude: &fakeClaude{desktop: "off", code: "off"}}
	w, err := fakemac.New(t.TempDir(), os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	r.w = w
	w.SetLatest("0.5.0")
	w.SetJobTime(time.Hour) // a job runs until the test ends it
	t.Setenv(fakemac.Record, "1")
	t.Setenv("TENTACLES_HOME", r.home)
	t.Setenv("PATH", w.Path())
	t.Cleanup(r.noPassword)
	return r
}

func (r *rig) deps() Deps {
	return Deps{
		Version: "0.5.0", Binary: os.Args[0], Now: r.now, Tick: 10 * time.Millisecond,
		Log:                  func(f string, a ...any) { r.do(func() { fmt.Fprintf(&r.logged, f+"\n", a...) }) },
		Notify:               func(n Notification) { r.do(func() { r.notes = append(r.notes, n) }) },
		SetIcon:              func(i Icon) { r.do(func() { r.icons = append(r.icons, i) }) },
		ShowWindow:           func() { r.do(func() { r.windows++ }) },
		HidePopover:          func() { r.do(func() { r.hidden++ }) },
		SetPopoverHeight:     func(h int) { r.do(func() { r.height = h }) },
		Visible:              func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.visible },
		LoginItem:            func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.login },
		SetLoginItem:         func(on bool) error { r.do(func() { r.login = on; r.logins++ }); return nil },
		NotificationsBlocked: func() bool { return false },
		OpenURL:              func(u string) { r.do(func() { r.opened = append(r.opened, u) }) },
		Reveal:               func(p string) { r.do(func() { r.revealed = append(r.revealed, p) }) },
		CopyText:             func(s string) { r.do(func() { r.copied = s }) },
		Offline:              func() bool { return false },
		Updater:              r.update,
		Claude:               r.claude,
		ClaudeConfig:         "{config}",
		Skill:                []byte("skill"),
		Exe:                  "/Users/jobs/Downloads/tentacles.app/Contents/MacOS/x",
	}
}

func (r *rig) start(change ...func(*Deps)) *Service {
	d := r.deps()
	for _, c := range change {
		c(&d)
	}
	r.s = New(d)
	r.t.Cleanup(r.s.Close)
	return r.s
}

// pretend is a Mac that works, has let this one in and knows the password.
func pretend() fakemac.Mac {
	return fakemac.Mac{PasswordSum: fakemac.Sum(password), LetIn: true, Report: report.Report{
		Version: "0.5.0", Jobs: []report.Job{}, Extensions: []string{},
		Status: &report.Status{Mode: "working", LidClosed: true, OnAC: true, Version: "0.5.0",
			Stats: &report.Stats{Cores: 8, CPUPercent: 12, MemoryTotal: 16 << 30}},
	}}
}

func addr(alias string) string { return alias + "-mac.local" }

// add puts a fake Mac in the world and on the list, the way the command does.
func (r *rig) add(alias string, m fakemac.Mac) {
	r.t.Helper()
	if err := r.w.Add(addr(alias), m); err != nil {
		r.t.Fatal(err)
	}
	r.list(func(l *macs.List) error { return l.Add(alias, "jobs@"+addr(alias)) })
}

func (r *rig) list(change func(*macs.List) error) {
	r.t.Helper()
	p, _ := macs.DefaultPath()
	l, err := macs.Load(p)
	if err == nil {
		err = change(l)
	}
	if err == nil {
		err = l.Save(p)
	}
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) set(alias string, change func(*fakemac.Mac)) {
	r.t.Helper()
	if err := r.w.Set(addr(alias), change); err != nil {
		r.t.Fatal(err)
	}
}

// wait asks for the state until ok likes it.
func (r *rig) wait(what string, ok func(State) bool) State {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		s := r.s.State()
		if ok(s) {
			return s
		}
		if time.Now().After(end) {
			b, _ := json.Marshal(s)
			r.t.Fatalf("waiting for %s: %s", what, b)
		}
	}
}

// eventually waits for a call to macOS, which is made from its own goroutine.
func (r *rig) eventually(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		r.mu.Lock()
		yes := ok()
		r.mu.Unlock()
		if yes {
			return
		}
		if time.Now().After(end) {
			r.t.Error("never: " + what)
			return
		}
	}
}

func find(s State, alias string) Mac {
	for _, m := range s.Macs {
		if m.Alias == alias {
			return m
		}
	}
	return Mac{}
}

func (r *rig) waitMac(alias, what string, ok func(Mac) bool) Mac {
	r.t.Helper()
	return find(r.wait(alias+" "+what, func(s State) bool { return ok(find(s, alias)) }), alias)
}

func (r *rig) mode(alias, mode string) Mac {
	r.t.Helper()
	return r.waitMac(alias, mode, func(m Mac) bool { return m.Mode == mode })
}

// call runs an action the way the window does.
func (r *rig) call(action string, in any, out any) *Error {
	r.t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		r.t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r.s.Handler().ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "POST", "/api/"+action, bytes.NewReader(body)))
	r.do(func() { r.states.Write(w.Body.Bytes()) })
	if w.Code != 200 {
		e := &Error{}
		if err := json.Unmarshal(w.Body.Bytes(), e); err != nil || e.Code == "" {
			r.t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
		if want := 400; e.Code == "failed" && w.Code != 500 || e.Code != "failed" && w.Code != want {
			r.t.Errorf("%s: status %d for %s", action, w.Code, e.Code)
		}
		return e
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			r.t.Fatalf("%s: %v: %s", action, err, w.Body)
		}
	}
	return nil
}

func (r *rig) must(action string, in any, out any) {
	r.t.Helper()
	if e := r.call(action, in, out); e != nil {
		r.t.Fatalf("%s: %s: %s", action, e.Code, e.Message)
	}
}

func (r *rig) wantCode(code, action string, in any) {
	r.t.Helper()
	if e := r.call(action, in, nil); e == nil || e.Code != code {
		r.t.Errorf("%s %v: got %+v, want code %s", action, in, e, code)
	}
}

type m = map[string]any

// noPassword looks for the password in everything the test left behind.
func (r *rig) noPassword() {
	if r.s != nil {
		b, _ := json.Marshal(r.s.State())
		r.states.Write(b)
	}
	leaked := func(s string) bool { return strings.Contains(s, "Zq7") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if leaked(r.states.String()) {
		r.t.Error("password in the state or in an answer")
	}
	if leaked(r.logged.String()) {
		r.t.Error("password in the log")
	}
	for _, n := range r.notes {
		if leaked(n.Body + n.Payload) {
			r.t.Error("password in a notification")
		}
	}
	for _, dir := range []string{r.w.Dir, r.home} {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if b, _ := os.ReadFile(p); leaked(string(b)) {
					r.t.Errorf("password in %s", p)
				}
			}
			return nil
		})
	}
}

type fakeUpdater struct {
	mu      sync.Mutex
	status  UpdateStatus
	next    UpdateStatus // what a check finds
	err     error
	checks  int
	starts  int
	refused error
	// download, when set, holds the release back until it is closed.
	download chan struct{}
	handed   int // how often the installer got the new app
	gaveUp   error
}

func (f *fakeUpdater) Status() UpdateStatus { f.mu.Lock(); defer f.mu.Unlock(); return f.status }
func (f *fakeUpdater) Check(context.Context) (UpdateStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks++
	if f.err != nil {
		return f.status, f.err
	}
	if f.next != (UpdateStatus{}) {
		under := f.status.State
		f.status = f.next
		if under == "downloading" {
			f.status.State = under // as the updater does: a check ends no run
		}
	}
	return f.status, nil
}
func (f *fakeUpdater) Start(ready func(string) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refused != nil {
		return f.refused
	}
	f.starts++
	f.status.State, f.status.Error = "downloading", ""
	go func(download chan struct{}, release string) {
		if download != nil {
			<-download
		}
		err := ready(release)
		f.mu.Lock()
		defer f.mu.Unlock()
		if err != nil {
			f.status.State, f.status.Error, f.gaveUp = "failed", "other", err
			return
		}
		f.handed++
	}(f.download, f.status.Latest)
	return nil
}
func (f *fakeUpdater) handedOver() int { f.mu.Lock(); defer f.mu.Unlock(); return f.handed }
func (f *fakeUpdater) started() int    { f.mu.Lock(); defer f.mu.Unlock(); return f.starts }

type fakeClaude struct {
	mu            sync.Mutex
	desktop, code string
	err           error
	skill         string
	restarts      int
	codeErr       error
	connects      int // of Claude Code
}

func (f *fakeClaude) lock() func()      { f.mu.Lock(); return f.mu.Unlock }
func (f *fakeClaude) State() string     { defer f.lock()(); return f.desktop }
func (f *fakeClaude) CodeState() string { defer f.lock()(); return f.code }
func (f *fakeClaude) Connect() error {
	defer f.lock()()
	if f.err != nil {
		f.desktop = "bad"
		return f.err
	}
	f.desktop = "restart"
	return nil
}
func (f *fakeClaude) Disconnect() error { defer f.lock()(); f.desktop = "off"; return f.err }
func (f *fakeClaude) Restart() error    { defer f.lock()(); f.desktop = "on"; f.restarts++; return f.err }
func (f *fakeClaude) Test(context.Context) (int, error) {
	defer f.lock()()
	if f.err != nil {
		return 0, f.err
	}
	return 2, nil
}
func (f *fakeClaude) ConfigPath() string { return "/tmp/claude_desktop_config.json" }
func (f *fakeClaude) ConnectCode(s []byte) error {
	defer f.lock()()
	f.connects++
	if f.codeErr != nil {
		return f.codeErr
	}
	f.skill, f.code = string(s), "on"
	return nil
}
func (f *fakeClaude) DisconnectCode() error { defer f.lock()(); f.code = "off"; return nil }

var errBroken = errors.New("broken")

func itoa(n int64) string { return fmt.Sprint(n) }
