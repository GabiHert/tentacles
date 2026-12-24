package desktop

import (
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func ended(d time.Duration) *time.Time { t := t0.Add(d); return &t }

// job ran for d and ended d after the app started.
func job(state string, d time.Duration) Job {
	j := Job{Name: "my-project-1", Project: "my-project", Command: "npm test", State: state, Started: t0}
	if state != "running" && state != "cancelling" {
		j.Ended = ended(d)
	}
	return j
}

func mac(mode string, jobs ...Job) Mac {
	return Mac{Alias: "office", Mode: mode, LastSeen: ended(0), answered: true, VersionState: "current", Jobs: jobs, Extensions: []Extension{}}
}

func with(macs ...Mac) State {
	return State{App: App{Settings: Settings{Notify: true}, Update: Update{State: "current"}}, Macs: macs}
}

func TestDurations(t *testing.T) {
	for d, want := range map[time.Duration]string{
		59 * time.Second:  "less than a minute",
		14 * time.Minute:  "14 min",
		time.Hour:         "1 h",
		108 * time.Minute: "1 h 48 min",
		52 * time.Hour:    "2 days, 4 hours",
		25 * time.Hour:    "1 day, 1 hour",
		48 * time.Hour:    "2 days",
	} {
		if got := duration(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

func TestNotifications(t *testing.T) {
	note := func(title, body, button string) []Notification {
		return []Notification{{Title: title, Body: body, Button: button}}
	}
	failed := job("failed", 14*time.Minute)
	failed.ExitCode, failed.Command, failed.Project = 1, "go test", "api"
	lid, charger, unknown := job("interrupted", 12*time.Minute), job("interrupted", 12*time.Minute), job("interrupted", 12*time.Minute)
	lid.Cause, charger.Cause = "lid", "charger"
	endless := unknown
	endless.Ended = nil
	before := job("interrupted", -time.Hour)
	before.Cause = "lid"
	first := mac("checking")
	first.LastSeen, first.answered, first.Jobs = nil, false, []Job{}
	updating := mac("unprotected")
	updating.VersionState = "updating"
	newOut := with()
	newOut.App.Update = Update{State: "new", Latest: "0.5.1"}
	auto := newOut
	auto.App.Settings.AutoUpdate = true
	off := with(mac("working", job("succeeded", 14*time.Minute)))
	off.App.Settings.Notify = false

	for _, c := range []struct {
		name     string
		old, new State
		want     []Notification
	}{
		{"succeeded", with(mac("working", job("running", 0))), with(mac("working", job("succeeded", 14*time.Minute))),
			note("Job succeeded on office", "npm test in my-project, 14 min", "Output")},
		{"failed", with(mac("working", job("running", 0))), with(mac("working", failed)),
			note("Job failed on office", "go test in api, exit code 1", "Output")},
		{"started and ended between two polls", with(mac("working")), with(mac("working", job("succeeded", time.Second))),
			note("Job succeeded on office", "npm test in my-project, less than a minute", "Output")},
		{"already ended", with(mac("working", job("succeeded", time.Minute))), with(mac("working", job("succeeded", time.Minute))), nil},
		{"first answer", with(first), with(mac("working", job("succeeded", time.Minute))), nil},
		{"new to the list", with(), with(mac("working", job("succeeded", time.Minute))), nil},
		{"cancelled", with(mac("working", job("running", 0))), with(mac("working", job("cancelled", time.Minute))), nil},
		{"off", with(mac("working", job("running", 0))), off, nil},
		{"lid", with(mac("working", job("running", 0))), with(mac("stopped", lid)),
			note("office stopped, and so did your job", "Its lid was opened after 12 min of npm test", "Details")},
		{"charger", with(mac("working", job("running", 0))), with(mac("stopped", charger)),
			note("office stopped, and so did your job", "Its charger was unplugged after 12 min of npm test", "Details")},
		{"unknown cause", with(mac("working", job("running", 0))), with(mac("stopped", unknown)),
			note("office stopped, and so did your job", "It stopped after 12 min of npm test", "Details")},
		{"interrupted with no known end", with(mac("working", job("running", 0))), with(mac("stopped", endless)),
			note("office stopped, and so did your job", "It stopped while npm test was running", "Details")},
		{"working again", with(mac("stopped", lid)), with(mac("working", lid)),
			note("office is working again", "You can run npm test once more", "Run again")},
		{"working again, no interruption", with(mac("stopped", job("succeeded", time.Minute))), with(mac("working", job("succeeded", time.Minute))), nil},
		{"interrupted before the app started", with(mac("stopped", before)), with(mac("working", before)), nil},
		{"unprotected", with(mac("working")), with(mac("unprotected")),
			note("office is unprotected", "Its guard stopped answering. New jobs are blocked", "Repair")},
		{"unprotected from the start", with(first), with(mac("unprotected")), nil},
		{"unprotected while updating", with(mac("working")), with(updating), nil},
		{"update", with(), newOut, note("tentacles 0.5.1 is out", "Open tentacles to install it", "")},
		{"update, automatic", with(), auto, note("tentacles 0.5.1 is out", "Installs when no window is open", "")},
		{"update, seen", newOut, newOut, nil},
	} {
		var got []Notification
		for _, n := range Notifications(c.old, c.new, t0) {
			got = append(got, Notification{Title: n.Title, Body: n.Body, Button: n.Button})
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestNotificationTargets(t *testing.T) {
	lid := job("interrupted", time.Minute)
	for _, c := range []struct {
		old, new State
		want     Show
	}{
		{with(mac("working", job("running", 0))), with(mac("working", job("succeeded", time.Minute))), Show{View: "mac", Mac: "office", Tab: "jobs", Job: "my-project-1"}},
		{with(mac("working", job("running", 0))), with(mac("stopped", lid)), Show{View: "mac", Mac: "office", Tab: "overview"}},
		{with(mac("stopped", lid)), with(mac("working", lid)), Show{View: "mac", Mac: "office", Tab: "jobs", Job: "my-project-1", Dialog: "newjob"}},
		{with(mac("working")), with(mac("unprotected")), Show{View: "mac", Mac: "office", Tab: "overview", Dialog: "repair"}},
	} {
		n := Notifications(c.old, c.new, t0)
		if len(n) != 1 {
			t.Fatalf("%+v", n)
		}
		if got, ok := parsePayload(n[0].Payload); !ok || got != c.want {
			t.Errorf("%s: %+v, want %+v", n[0].Title, got, c.want)
		}
	}
}

func TestIcon(t *testing.T) {
	fails := mac("working")
	fails.Extensions = []Extension{{Name: "orbstack", State: "fails"}}
	stopped := mac("working")
	stopped.Extensions = []Extension{{Name: "orbstack", State: "stopped"}}
	update := with(mac("working"))
	update.App.Update = Update{State: "new", Latest: "0.5.1"}
	for _, c := range []struct {
		name string
		s    State
		want Icon
	}{
		{"ready", with(mac("working")), Icon{Label: "tentacles, ready"}},
		{"maintenance takes jobs", with(mac("maintenance")), Icon{Label: "tentacles, ready"}},
		{"none", with(), Icon{Dimmed: true, Label: "tentacles, no Mac to send to"}},
		{"stopped", with(mac("stopped")), Icon{Dimmed: true, Label: "tentacles, no Mac to send to"}},
		{"one job", with(mac("working", job("running", 0))), Icon{Jobs: 1, Label: "tentacles, 1 job running"}},
		{"two jobs", with(mac("working", job("running", 0)), mac("maintenance", job("cancelling", 0))), Icon{Jobs: 2, Label: "tentacles, 2 jobs running"}},
		{"jobs of a silent Mac", with(mac("noanswer", job("running", 0))), Icon{Dimmed: true, Label: "tentacles, no Mac to send to"}},
		{"fails", with(fails), Icon{NeedsYou: true, Label: "tentacles needs you"}},
		{"stopped software", with(stopped), Icon{NeedsYou: true, Label: "tentacles needs you"}},
		{"update", update, Icon{NeedsYou: true, Label: "tentacles needs you"}},
		{"interrupted since opened", with(mac("working", job("interrupted", time.Hour))), Icon{NeedsYou: true, Label: "tentacles needs you"}},
		{"interrupted and seen", with(mac("working", job("interrupted", -time.Hour))), Icon{Label: "tentacles, ready"}},
	} {
		if got := IconFor(c.s, t0); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestVersionState(t *testing.T) {
	for _, c := range []struct{ app, mac, want string }{
		{"0.5.0", "0.5.0", "current"},
		{"0.5.0", "v0.4.9", "old"},
		{"0.5.0", "0.10.0", "current"},
		{"0.10.0", "0.9.0", "old"},
		{"0.5.0", "0.5.0-rc.1", "old"},
		{"dev", "0.1.0", "current"},
		{"0.5.0", "dev", "current"},
		{"0.5.0", "", "unknown"},
	} {
		if got := versionState(c.app, c.mac); got != c.want {
			t.Errorf("app %s, mac %s: %s, want %s", c.app, c.mac, got, c.want)
		}
	}
}

func TestLoginAllowed(t *testing.T) {
	for _, c := range []struct {
		exe      string
		isolated bool
		want     bool
	}{
		{"/Applications/tentacles.app/Contents/MacOS/x", false, true},
		{"/Users/jobs/Applications/tentacles.app/Contents/MacOS/x", false, true},
		{"/Users/jobs/Downloads/tentacles.app/Contents/MacOS/x", false, false},
		{"/Applications/tentacles.app/Contents/MacOS/x", true, false},
	} {
		if got := loginAllowed(c.exe, "/Users/jobs", c.isolated); got != c.want {
			t.Errorf("%+v: %t", c, got)
		}
	}
}
