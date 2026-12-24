package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
)

// fresh is a Mac that nobody has set up.
func fresh() fakemac.Mac {
	mac := pretend()
	mac.LetIn, mac.NotInstalled, mac.Report.Status, mac.Report.Version = false, true, nil, ""
	return mac
}

func step(s State) string {
	if s.Setup == nil {
		return ""
	}
	return s.Setup.Step
}

func items(s State) string {
	var out []string
	if s.Setup != nil {
		for _, i := range s.Setup.Items {
			out = append(out, strings.TrimSuffix(i.ID+":"+i.State+":"+i.Error, ":"))
		}
	}
	return strings.Join(out, " ")
}

func TestSetup(t *testing.T) {
	r := newRig(t)
	r.w.Add("new-mac.local", fresh())
	r.add("office", pretend())
	s := r.start()
	connect := m{"address": "jobs@new-mac.local", "alias": "studio"}

	r.wantCode("badaddress", "setupConnect", m{"address": "new-mac.local", "alias": "studio"})
	r.wantCode("badaddress", "setupConnect", m{"address": "jobs@-x", "alias": "studio"})
	r.wantCode("badname", "setupConnect", m{"address": "jobs@new-mac.local", "alias": "My Mac"})
	r.wantCode("taken", "setupConnect", m{"address": "jobs@new-mac.local", "alias": "office"})
	r.wantCode("unreachable", "setupConnect", m{"address": "jobs@ghost-mac.local", "alias": "ghost"})
	r.wantCode("failed", "setupPrepare", m{"password": password})
	r.wantCode("expired", "setupPrepare", m{"password": ""})

	r.must("setupConnect", connect, nil)
	got := s.State().Setup
	if got == nil || got.Step != "verify" || got.Alias != "studio" || got.User != "jobs" || got.Address != "new-mac.local" ||
		!strings.HasPrefix(got.Fingerprint, "SHA256:") || got.Known || got.Items == nil {
		t.Fatalf("%+v", got)
	}

	r.wantCode("password", "setupPrepare", m{"password": "wrong"})
	if step(s.State()) != "verify" {
		t.Errorf("after a wrong password: %s %s", step(s.State()), items(s.State()))
	}
	// The wrong one is forgotten.
	r.wantCode("expired", "setupPrepare", m{"password": ""})

	r.set("new", func(mac *fakemac.Mac) {})
	r.w.Set("new-mac.local", func(mac *fakemac.Mac) { mac.NotAdmin = true })
	r.wantCode("notadmin", "setupPrepare", m{"password": password})
	if got := items(s.State()); step(s.State()) != "preparing" || got != "key:done access:done guard:failed:other" {
		t.Errorf("%s: %s", step(s.State()), got)
	}
	r.w.Set("new-mac.local", func(mac *fakemac.Mac) { mac.NotAdmin = false })
	r.must("setupPrepare", m{"password": ""}, nil) // the one still held
	if got := items(s.State()); step(s.State()) != "software" || got != "key:done access:done guard:done" {
		t.Errorf("%s: %s", step(s.State()), got)
	}
	p, _ := macs.DefaultPath()
	if l, _ := macs.Load(p); l.Macs["studio"] != "jobs@new-mac.local" {
		t.Errorf("list %+v", l)
	}
	r.mode("studio", "maintenance")

	r.w.Set("new-mac.local", func(mac *fakemac.Mac) {
		mac.Software = map[string]string{"orbstack": "curl: (6) Could not resolve host: orbstack.dev",
			"disk-limit": "only 3 GB free; 30 GB are needed, to leave 10 GB for the owner"}
	})
	install := m{"extensions": []string{"orbstack", "disk-limit", "claude-code"}}
	// An unknown name is refused before the first one is installed.
	r.wantCode("failed", "setupInstall", m{"extensions": []string{"disk-limit", "claude-code", "nothing"}})
	if got := items(s.State()); step(s.State()) != "software" || got != "key:done access:done guard:done" || r.w.Count("ssh", "new-mac.local", ".new") != 0 {
		t.Errorf("%s: %s", step(s.State()), got)
	}
	if e := r.call("setupInstall", install, nil); e == nil || e.Code != "failed" {
		t.Errorf("%+v", e)
	}
	// disk-limit goes first, so that the containers share its limit.
	want := "key:done access:done guard:done disk-limit:failed:space orbstack:failed:download claude-code:done"
	if got := items(s.State()); step(s.State()) != "installing" || got != want {
		t.Errorf("%s: %s", step(s.State()), got)
	}
	if d := s.State().Setup.Items[3].Detail; !strings.Contains(d, "30 GB are needed") {
		t.Errorf("detail %q", d)
	}
	r.w.Set("new-mac.local", func(mac *fakemac.Mac) { mac.Down = true })
	r.wantCode("connection", "setupInstall", install)
	if got := items(s.State()); !strings.Contains(got, "disk-limit:failed:connection orbstack:waiting") {
		t.Errorf("%s", got)
	}
	r.w.Set("new-mac.local", func(mac *fakemac.Mac) { mac.Down, mac.Software = false, nil })
	r.must("setupInstall", install, nil)
	if step(s.State()) != "done" {
		t.Errorf("%s: %s", step(s.State()), items(s.State()))
	}
	if s.holds() {
		t.Error("the password is kept after the setup")
	}
	r.must("setupFinish", m{}, nil)
	if s.State().Setup != nil {
		t.Error("still in setup")
	}
}

func TestSetupWithoutSoftware(t *testing.T) {
	r := newRig(t)
	r.w.Add("new-mac.local", fresh())
	s := r.start()
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "studio"}, nil)
	r.must("setupPrepare", m{"password": password}, nil)
	if !s.holds() {
		t.Error("no password for the software step")
	}
	r.must("setupInstall", m{"extensions": []string{}}, nil)
	if step(s.State()) != "done" || s.holds() {
		t.Errorf("%s holds=%t", step(s.State()), s.holds())
	}
}

func TestSetupChangedKeyAndStop(t *testing.T) {
	r := newRig(t)
	r.w.Add("new-mac.local", fresh())
	os.MkdirAll(filepath.Join(r.home, ".ssh"), 0o700)
	known := filepath.Join(r.home, ".ssh", "known_hosts")
	os.WriteFile(known, []byte("new-mac.local ssh-ed25519 "+fakemac.KeyBlob("another")+"\n"), 0o600)
	s := r.start()
	connect := m{"address": "jobs@new-mac.local", "alias": "studio"}
	r.must("setupConnect", connect, nil)
	if step(s.State()) != "changed" {
		t.Errorf("%+v", s.State().Setup)
	}
	r.wantCode("keychanged", "setupPrepare", m{"password": password})
	r.must("setupStop", m{}, nil)
	if s.State().Setup != nil || s.holds() {
		t.Error("not forgotten")
	}

	// Stop while it works: what comes late counts for nothing.
	os.Remove(known)
	r.must("setupConnect", connect, nil)
	r.w.Set("new-mac.local", func(mac *fakemac.Mac) { mac.DelayMS = 1500 })
	done := make(chan *Error)
	go func() { done <- r.call("setupPrepare", m{"password": password}, nil) }()
	r.wait("preparing", func(s State) bool { return step(s) == "preparing" })
	r.wantCode("busy", "setupPrepare", m{"password": password})
	r.wantCode("busy", "setupConnect", connect)
	r.must("setupStop", m{}, nil)
	<-done
	if s.State().Setup != nil || s.holds() {
		t.Errorf("came back: %+v", s.State().Setup)
	}
	p, _ := macs.DefaultPath()
	if l, _ := macs.Load(p); len(l.Macs) != 0 {
		t.Errorf("added: %v", l.Macs)
	}
}

func TestSetupPasswordExpires(t *testing.T) {
	r := newRig(t)
	r.w.Add("new-mac.local", fresh())
	s := r.start()
	if s.d.PasswordTTL != 15*time.Minute {
		t.Errorf("kept for %v", s.d.PasswordTTL)
	}
	// expire is those 15 minutes going by.
	expire := func() {
		t.Helper()
		s.mu.Lock()
		s.setup.expiry.Reset(time.Millisecond)
		s.mu.Unlock()
		for end := time.Now().Add(20 * time.Second); s.holds() && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		if s.holds() {
			t.Fatal("still held")
		}
	}
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "studio"}, nil)
	r.must("setupPrepare", m{"password": password}, nil)
	expire()
	// Try again after preparing finds it gone.
	s.mu.Lock()
	s.setup.view.Step = "preparing"
	s.mu.Unlock()
	r.wantCode("expired", "setupPrepare", m{"password": ""})
	if step(s.State()) != "verify" {
		t.Errorf("%s", step(s.State()))
	}
	r.must("setupPrepare", m{"password": password}, nil)
	expire()
	// Software that needs it asks for it again.
	r.wantCode("password", "setupInstall", m{"extensions": []string{"claude-code"}})
	if step(s.State()) != "verify" {
		t.Errorf("%s", step(s.State()))
	}
}

// The last step says that Claude Code on this Mac can send jobs there.
func TestSetupConnectsClaudeCode(t *testing.T) {
	for _, c := range []struct {
		name, before, after string
		err                 error
		connects            int
	}{
		{"off", "off", "on", nil, 1},
		{"not installed", "missing", "missing", nil, 0},
		{"already on", "on", "on", nil, 0},
		{"it fails", "off", "off", errBroken, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.claude.code, r.claude.codeErr = c.before, c.err
			r.w.Add("new-mac.local", fresh())
			s := r.start()
			r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "studio"}, nil)
			// A preparation that fails connects nothing.
			r.wantCode("password", "setupPrepare", m{"password": "wrong"})
			if r.claude.connects != 0 {
				t.Error("connected before the Mac was ready")
			}
			r.must("setupPrepare", m{"password": password}, nil)
			if step(s.State()) != "software" || s.State().Claude.Code != c.after || r.claude.connects != c.connects {
				t.Errorf("%s, code %s, %d calls", step(s.State()), s.State().Claude.Code, r.claude.connects)
			}
			if c.after == "on" && c.connects == 1 && r.claude.skill != "skill" {
				t.Errorf("skill %q", r.claude.skill)
			}
			r.do(func() {
				if logged := strings.Contains(r.logged.String(), "broken"); logged != (c.err != nil) {
					t.Errorf("log: %s", r.logged.String())
				}
			})
		})
	}
}

// A Mac prepared from another one takes no password.
func TestSetupOfAMacThatOnlyTakesKeys(t *testing.T) {
	r := newRig(t)
	mac := fresh()
	mac.KeyOnly = true
	r.w.Add("new-mac.local", mac)
	s := r.start()
	r.must("setupConnect", m{"address": "jobs@new-mac.local", "alias": "studio"}, nil)
	e := r.call("setupPrepare", m{"password": password}, nil)
	if e == nil || e.Code != "failed" || !strings.Contains(e.Message, "050-tentacles.conf") {
		t.Errorf("%+v", e)
	}
	if got := s.State().Setup.Items[1]; got.State != "failed" || got.Detail != e.Message {
		t.Errorf("%+v", got)
	}
}
