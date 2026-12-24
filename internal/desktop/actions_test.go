package desktop

import (
	"errors"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
	"tentacles/internal/report"
)

func TestEveryActionOfTheWindowHasAHandler(t *testing.T) {
	b, err := os.ReadFile("../../app/frontend/src/api.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, block, ok := strings.Cut(string(b), "export interface Actions {\n")
	block, _, ok2 := strings.Cut(block, "\n}")
	if !ok || !ok2 {
		t.Fatal("no Actions in api.ts")
	}
	var want []string
	for _, f := range regexp.MustCompile(`(?m)^  (\w+): \{`).FindAllStringSubmatch(block, -1) {
		want = append(want, f[1])
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(actions)); !slices.Equal(got, want) || len(want) < 30 {
		t.Errorf("handlers %v\napi.ts   %v", got, want)
	}
}

func TestHandler(t *testing.T) {
	r := newRig(t)
	r.start()
	for _, c := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/api/state", "", 200},
		{"POST", "/api/copy", `{"text":"x"}`, 200},
		{"POST", "/api/copy", ``, 200},
		{"POST", "/api/copy", `{`, 500},
		{"POST", "/api/nothing", `{}`, 500},
		{"GET", "/api/copy", ``, 500},
		{"POST", "/api/pause", `{"mac":"nobody"}`, 500},
		{"GET", "/elsewhere", ``, 404},
	} {
		w := httptest.NewRecorder()
		r.s.Handler().ServeHTTP(w, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		if w.Code != c.status {
			t.Errorf("%s %s %s: %d, want %d: %s", c.method, c.path, c.body, w.Code, c.status, w.Body)
		}
		if c.status != 200 && c.status != 404 && !strings.Contains(w.Body.String(), `"code":"failed","message":"`) {
			t.Errorf("%s: %s", c.path, w.Body)
		}
	}
}

func TestPauseAndResume(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start()
	r.mode("office", "working")
	r.must("pause", m{"mac": "office"}, nil)
	if got := find(r.s.State(), "office"); got.Mode != "maintenance" || got.MaintenanceUntil == nil {
		t.Errorf("after pause: %+v", got)
	}
	r.must("resume", m{"mac": "office"}, nil)
	if got := find(r.s.State(), "office"); got.Mode != "working" {
		t.Errorf("after resume: %+v", got)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.KeyChanged = true })
	r.wantCode("keychanged", "pause", m{"mac": "office"})
	if got := find(r.s.State(), "office").Mode; got != "keychanged" {
		t.Errorf("mode %s", got)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.KeyChanged, mac.Down = false, true })
	r.wantCode("connection", "pause", m{"mac": "office"})
}

// A report asked for before an action is not shown after it.
func TestAnActionOutlivesAnOlderPoll(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.show(true)
	r.start()
	r.mode("office", "working")
	r.set("office", func(mac *fakemac.Mac) { mac.DelayMS = 700 })
	for range 3 {
		r.advance(6 * time.Second) // a poll starts
		time.Sleep(100 * time.Millisecond)
		r.must("pause", m{"mac": "office"}, nil)
		if got := find(r.s.State(), "office").Mode; got != "maintenance" {
			t.Fatalf("after pause: %s", got)
		}
		r.must("resume", m{"mac": "office"}, nil)
		if got := find(r.s.State(), "office").Mode; got != "working" {
			t.Fatalf("after resume: %s", got)
		}
	}
}

func TestJobs(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Slots = 1
	mac.Output = map[string]string{"old-1": "line one\nline two\n"}
	mac.Report.Jobs = []report.Job{{Name: "old-1", Project: "old", Command: []string{"make"}, State: "succeeded",
		Started: time.Now().Add(-time.Hour), Ended: time.Now().Add(-time.Minute)}}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	project := filepath.Join(r.home, "Code", "my-project")
	os.MkdirAll(project, 0o755)

	var out struct{ Text, Job, Folder string }
	r.must("output", m{"mac": "office", "job": "old-1"}, &out)
	if out.Text != "line one\nline two\n" {
		t.Errorf("output %q", out.Text)
	}

	r.wantCode("nofolder", "startJob", m{"mac": "office", "folder": r.home + "/nothing", "command": "make"})
	r.wantCode("nofolder", "startJob", m{"mac": "office", "folder": "relative", "command": "make"})
	r.wantCode("failed", "startJob", m{"mac": "office", "folder": project, "command": "  "})

	r.must("startJob", m{"mac": "office", "folder": "~/Code/my-project", "command": "npm ci && npm test"}, &out)
	job := find(r.s.State(), "office").Jobs[0]
	if job.Name != out.Job || job.State != "running" || job.Command != "npm ci && npm test" || job.Folder != "~/Code/my-project" {
		t.Errorf("started %q: %+v", out.Job, job)
	}
	// Another one is never refused: it waits its turn.
	var next struct{ Job, State, Why string }
	r.must("startJob", m{"mac": "office", "folder": project, "command": "make"}, &next)
	if next.State != "waiting" || next.Why == "" {
		t.Errorf("second job: %+v", next)
	}
	r.must("cancelJob", m{"mac": "office", "job": next.Job}, nil)
	r.wantCode("failed", "cancelJob", m{"mac": "office", "job": "nope"})
	r.must("cancelJob", m{"mac": "office", "job": out.Job}, nil)
	if got := jobNamed(find(r.s.State(), "office"), out.Job); got.State != "cancelled" {
		t.Errorf("cancelled: %+v", got)
	}

	r.must("pull", m{"mac": "office", "job": out.Job, "folder": project, "path": "dist/"}, &out)
	if out.Folder != "~/Code/my-project" {
		t.Errorf("pulled into %q", out.Folder)
	}
	r.wantCode("badpath", "pull", m{"mac": "office", "job": out.Job, "folder": project, "path": "../x"})
	r.wantCode("badpath", "pull", m{"mac": "office", "job": "old-1", "folder": project, "path": "a b"})
	r.wantCode("nofolder", "pull", m{"mac": "office", "job": "old-1", "folder": r.home + "/no", "path": "dist"})
	r.set("office", func(mac *fakemac.Mac) {
		mac.Fail = map[string]string{"rsync": "rsync: link_stat: No such file or directory"}
	})
	r.wantCode("missingpath", "pull", m{"mac": "office", "job": "old-1", "folder": project, "path": "dist"})

	r.set("office", func(mac *fakemac.Mac) { mac.Fail = nil })
	r.must("cleanJobs", m{"mac": "office", "projects": false}, nil)
	if got := find(r.s.State(), "office").Jobs; len(got) != 0 {
		t.Errorf("cleaned: %+v", got)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.Report.Status.Mode = "stopped" })
	r.wantCode("blocked", "startJob", m{"mac": "office", "folder": project, "command": "make"})
}

// A job that starts and ends between two polls is told once.
func TestNotifiesOnce(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Jobs = []report.Job{{Name: "old-1", Project: "old", Command: []string{"make"}, State: "succeeded",
		Started: time.Now().Add(-time.Hour), Ended: time.Now().Add(-time.Minute)}}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	r.set("office", func(mac *fakemac.Mac) {
		mac.Report.Jobs = append([]report.Job{{Name: "new-1", Project: "api", Command: []string{"go", "test"},
			State: "failed", ExitCode: 1, Started: time.Now(), Ended: time.Now()}}, mac.Report.Jobs...)
	})
	for range 3 {
		r.must("refresh", m{"mac": "office"}, nil)
	}
	time.Sleep(100 * time.Millisecond)
	r.do(func() {
		if len(r.notes) != 1 || r.notes[0].Title != "Job failed on office" {
			t.Errorf("%+v", r.notes)
		}
	})
	r.s.Open(r.notes[0].Payload)
	if got := r.s.State().Show; got.ID != 1 || got.Mac != "office" || got.Job != "new-1" || got.Tab != "jobs" {
		t.Errorf("show %+v", got)
	}
	r.eventually("the window", func() bool { return r.windows == 1 })
	r.s.Open("nonsense")
}

func TestIconFollows(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start()
	last := func() (i Icon) {
		r.do(func() {
			if len(r.icons) > 0 {
				i = r.icons[len(r.icons)-1]
			}
		})
		return i
	}
	eventually := func(label string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); last().Label != label; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("icon %+v, want %s", last(), label)
			}
		}
	}
	eventually("tentacles, ready")
	r.set("office", func(mac *fakemac.Mac) {
		mac.Report.Jobs = []report.Job{{Name: "a-1", Project: "a", Command: []string{"make"}, State: "interrupted",
			Started: time.Now(), Ended: time.Now().Add(time.Second)}}
	})
	r.must("refresh", m{}, nil)
	eventually("tentacles needs you")
	r.advance(time.Minute)
	r.s.Shown()
	eventually("tentacles, ready")
}

func TestCheckAndInstallExtensions(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Extensions = []string{"orbstack", "claude-code"}
	mac.Software = map[string]string{"orbstack": "no docker"}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	states := func() map[string]string {
		out := map[string]string{}
		for _, e := range find(r.s.State(), "office").Extensions {
			out[e.Name] = e.State
		}
		return out
	}
	if got := states(); got["orbstack"] != "unknown" || got["disk-limit"] != "none" {
		t.Errorf("%v", got)
	}
	r.must("checkExtensions", m{"mac": "office"}, nil)
	if got := states(); got["orbstack"] != "fails" || got["claude-code"] != "ok" || got["disk-limit"] != "none" {
		t.Errorf("%v", got)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.Software["orbstack"] = "" })
	r.must("checkExtensions", m{"mac": "office", "name": "orbstack"}, nil)
	if got := states(); got["orbstack"] != "ok" {
		t.Errorf("%v", got)
	}

	r.wantCode("password", "installExtension", m{"mac": "office", "name": "disk-limit", "password": "wrong"})
	if got := states(); got["disk-limit"] != "none" {
		t.Errorf("after a wrong password: %v", got)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.NotAdmin = true })
	r.wantCode("notadmin", "installExtension", m{"mac": "office", "name": "disk-limit", "password": password})

	r.set("office", func(mac *fakemac.Mac) {
		mac.NotAdmin, mac.DelayMS = false, 1000
		mac.Software["disk-limit"] = "only 3 GB free"
	})
	done := make(chan *Error)
	go func() {
		done <- r.call("installExtension", m{"mac": "office", "name": "disk-limit", "password": password}, nil)
	}()
	r.waitMac("office", "installing", func(mac Mac) bool {
		return slices.ContainsFunc(mac.Extensions, func(e Extension) bool {
			return e.Name == "disk-limit" && e.State == "installing" && strings.Contains(e.Log, "installing disk-limit")
		})
	})
	r.wantCode("busy", "installExtension", m{"mac": "office", "name": "orbstack", "password": password})
	r.wantCode("busy", "updateMac", m{"mac": "office", "password": password})
	r.wantCode("busy", "cleanJobs", m{"mac": "office", "projects": true})
	r.wantCode("busy", "removeMac", m{"mac": "office"})
	if e := <-done; e == nil || e.Code != "failed" {
		t.Errorf("%+v", e)
	}
	got := find(r.s.State(), "office").Extensions[2]
	if got.State != "fails" || !strings.Contains(got.Log, "only 3 GB free") {
		t.Errorf("%+v", got)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.Software["disk-limit"], mac.DelayMS = "", 0 })
	r.must("installExtension", m{"mac": "office", "name": "disk-limit", "password": password}, nil)
	if got := states(); got["disk-limit"] != "ok" {
		t.Errorf("%v", got)
	}
	r.wantCode("failed", "installExtension", m{"mac": "office", "name": "nothing", "password": password})
}

func TestOwnExtensions(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.start()
	var out struct{ File string }
	r.must("createExtension", m{"name": "node"}, &out)
	if out.File != filepath.Join(r.home, ".config", "tentacles", "extensions", "node.sh") {
		t.Errorf("%s", out.File)
	}
	r.wantCode("taken", "createExtension", m{"name": "node"})
	r.wantCode("badname", "createExtension", m{"name": "No Good"})
	os.WriteFile(out.File, []byte("# description: Node, for builds\ncheck() { :; }\ninstall() { :; }\n"), 0o644)
	got := r.waitMac("office", "lists it", func(mac Mac) bool {
		return len(mac.Extensions) == 4 && mac.Extensions[3].Description == "Your extension, node, for builds"
	}).Extensions[3]
	if got.Name != "node" || got.Title != "node" || !got.Own || got.State != "none" {
		t.Errorf("%+v", got)
	}
}

func TestUpdateMac(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Version = "0.4.0"
	r.add("office", mac)
	r.start()
	r.waitMac("office", "old", func(mac Mac) bool { return mac.VersionState == "old" })

	r.wantCode("password", "updateMac", m{"mac": "office", "password": "wrong"})
	if got := find(r.s.State(), "office"); got.VersionState != "old" {
		t.Errorf("after a wrong password: %s", got.VersionState)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.Fail = map[string]string{"install": "launchctl failed"}; mac.DelayMS = 600 })
	r.wantCode("failed", "updateMac", m{"mac": "office", "password": password})
	if got := find(r.s.State(), "office"); got.VersionState != "failed" {
		t.Errorf("after a failure: %s", got.VersionState)
	}
	r.set("office", func(mac *fakemac.Mac) { mac.Fail = nil })
	done := make(chan *Error)
	go func() { done <- r.call("updateMac", m{"mac": "office", "password": password}, nil) }()
	r.waitMac("office", "updating", func(mac Mac) bool { return mac.VersionState == "updating" })
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	got := find(r.s.State(), "office")
	if got.VersionState != "current" || got.Version != "0.5.0" || got.Mode != "maintenance" {
		t.Errorf("%+v", got)
	}
}

func TestRemoveAndSignIn(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.add("studio", pretend())
	r.start()
	r.mode("studio", "working")
	r.wantCode("badtoken", "signIn", m{"mac": "office", "token": "  "})
	r.wantCode("badtoken", "signIn", m{"mac": "office", "token": "a b"})
	r.must("signIn", m{"mac": "office", "token": "sk-token"}, nil)
	if !find(r.s.State(), "office").ClaudeSignedIn {
		t.Error("not signed in")
	}
	r.must("removeMac", m{"mac": "office"}, nil)
	s := r.s.State()
	if len(s.Macs) != 1 || !s.Macs[0].Default {
		t.Errorf("%+v", s.Macs)
	}
	p, _ := macs.DefaultPath()
	if l, _ := macs.Load(p); l.Default != "studio" || len(l.Macs) != 1 {
		t.Errorf("%+v", l)
	}
}

func TestSettings(t *testing.T) {
	r := newRig(t)
	s := r.start()
	got := s.State().App.Settings
	if got != (Settings{AutoUpdate: true, Notify: true}) {
		t.Errorf("first run: %+v", got)
	}
	r.must("setSettings", m{"notify": false, "openAtLogin": true}, nil)
	if got := s.State().App.Settings; got != (Settings{AutoUpdate: true, OpenAtLogin: true}) {
		t.Errorf("%+v", got)
	}
	r.do(func() {
		if r.logins != 0 {
			t.Error("a login item was touched outside Applications")
		}
	})
	s.Close()
	file := filepath.Join(r.home, ".config", "tentacles", "app.json")
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), `"notify": false`) {
		t.Errorf("%s %v", b, err)
	}
	// The next version knows it was updated, and what was chosen.
	s = r.start(func(d *Deps) { d.Version = "0.6.0" })
	if got := s.State().App; got.Settings.Notify || got.Update.State != "updated" {
		t.Errorf("%+v", got)
	}
	r.must("openNotificationSettings", m{}, nil)
	r.must("copy", m{"text": "hello"}, nil)
	r.must("popoverHeight", m{"height": 500}, nil)
	r.must("closePopover", m{}, nil)
	r.must("openWindow", m{"view": "claude"}, nil)
	if got := s.State().Show; got.View != "claude" || got.ID != 1 {
		t.Errorf("%+v", got)
	}
	r.wantCode("failed", "openWindow", m{"view": "nowhere"})
	r.eventually("the calls to macOS", func() bool {
		return r.copied == "hello" && r.height == 500 && r.hidden == 2 && r.windows == 1 && len(r.opened) == 1
	})
}

func TestUpdates(t *testing.T) {
	r := newRig(t)
	r.update.next = UpdateStatus{State: "idle", Latest: "0.5.1", Newer: true}
	r.show(true)
	s := r.start()
	r.wait("a release", func(s State) bool { return s.App.Update.State == "new" })
	if u := s.State().App.Update; u.Latest != "0.5.1" || u.CheckedAt == nil {
		t.Errorf("%+v", u)
	}
	time.Sleep(50 * time.Millisecond)
	if r.update.started() != 0 {
		t.Error("installed while a window is open")
	}
	r.show(false)
	r.wait("downloading", func(s State) bool { return s.App.Update.State == "downloading" })
	if r.update.started() != 1 {
		t.Errorf("started %d times", r.update.started())
	}
	// It failed: the app does not try the same release again by itself.
	r.update.mu.Lock()
	r.update.status.State, r.update.status.Error = "failed", "signature"
	r.update.mu.Unlock()
	r.wait("failed", func(s State) bool { return s.App.Update.State == "failed" && s.App.Update.Error == "signature" })
	time.Sleep(50 * time.Millisecond)
	if r.update.started() != 1 {
		t.Errorf("started %d times", r.update.started())
	}
	r.must("installUpdate", m{}, nil)
	if got := s.State().App.Update.State; got != "downloading" {
		t.Errorf("%s", got)
	}

	r.update.mu.Lock()
	r.update.status, r.update.next, r.update.err = UpdateStatus{State: "idle"}, UpdateStatus{}, errors.New("offline")
	r.update.mu.Unlock()
	r.must("checkUpdate", m{}, nil)
	if u := s.State().App.Update; u.State != "failed" || u.Error != "network" {
		t.Errorf("%+v", u)
	}
	r.update.mu.Lock()
	r.update.err, r.update.refused = nil, errors.New("not running from an app bundle")
	r.update.mu.Unlock()
	r.must("checkUpdate", m{}, nil)
	if u := s.State().App.Update; u.State != "current" {
		t.Errorf("%+v", u)
	}
	if e := r.call("installUpdate", m{}, nil); e == nil || e.Message != "not running from an app bundle" {
		t.Errorf("%+v", e)
	}
}

func TestClaude(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	s := r.start()
	want := func(desktop, code string) {
		t.Helper()
		if c := s.State().Claude; c.Desktop != desktop || c.Code != code {
			t.Errorf("%+v, want %s %s", c, desktop, code)
		}
	}
	r.must("connectDesktop", m{}, nil)
	want("restart", "off")
	r.must("restartDesktop", m{}, nil)
	want("on", "off")
	var out struct{ Macs int }
	r.must("testDesktop", m{}, &out)
	if out.Macs != 2 {
		t.Errorf("%d", out.Macs)
	}
	r.must("disconnectDesktop", m{}, nil)
	r.must("connectCode", m{}, nil)
	want("off", "on")
	if r.claude.skill != "skill" {
		t.Errorf("skill %q", r.claude.skill)
	}
	r.must("disconnectCode", m{}, nil)
	r.claude.mu.Lock()
	r.claude.desktop = "missing"
	r.claude.mu.Unlock()
	r.must("lookForClaude", m{}, nil)
	want("missing", "off")
	r.must("showDesktopConfig", m{}, nil)
	r.do(func() {
		if len(r.revealed) != 1 {
			t.Errorf("%v", r.revealed)
		}
	})
	r.claude.mu.Lock()
	r.claude.err = errBroken
	r.claude.mu.Unlock()
	r.wantCode("badconfig", "connectDesktop", m{})
	r.wantCode("failed", "testDesktop", m{})
}

func TestLoginItemOfAnInstalledApp(t *testing.T) {
	r := newRig(t)
	s := r.start(func(d *Deps) {
		d.Exe = "/Applications/tentacles.app/Contents/MacOS/x"
		d.installed = true
	})
	r.wait("open at login", func(s State) bool { return s.App.Settings.OpenAtLogin })
	r.must("setSettings", m{"openAtLogin": false}, nil)
	if s.State().App.Settings.OpenAtLogin {
		t.Error("still on")
	}
	s.Close()
	r.start(func(d *Deps) { d.Exe, d.installed = "/Applications/tentacles.app/Contents/MacOS/x", true })
	r.do(func() {
		if r.logins != 2 || r.login {
			t.Errorf("%d calls, on=%t: the choice was not kept", r.logins, r.login)
		}
	})
}
