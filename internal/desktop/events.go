package desktop

// What the icon says and what is worth a notification. Both only look at the
// state, so a table can test every case.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Icon is what the menu bar item says.
type Icon struct {
	Jobs     int    // running now, shown as a number
	NeedsYou bool   // a red dot
	Dimmed   bool   // no Mac takes jobs
	Label    string // for VoiceOver and the tooltip
}

// Notification is one message for macOS. A later one with the same ID
// replaces it, and Payload comes back to Open when it is clicked.
type Notification struct {
	ID, Title, Body, Button, Payload string
}

// Buttons are every button a notification may have.
var Buttons = []string{"Output", "Details", "Run again", "Repair"}

// takesJobs says whether a Mac in this mode takes jobs; live, whether it
// tells what they are doing.
func takesJobs(mode string) bool { return mode == "working" || mode == "maintenance" }
func live(mode string) bool      { return takesJobs(mode) || mode == "stopped" }

// running is a job that takes a place now; pending, one that has yet to end.
func running(state string) bool {
	return state == "running" || state == "paused" || state == "cancelling"
}
func pending(state string) bool { return state == "waiting" || running(state) }

// IconFor is the icon for a state. opened is when the popover or the window
// was last looked at.
func IconFor(s State, opened time.Time) Icon {
	i := Icon{Dimmed: true, NeedsYou: updateOut(s.App.Update)}
	for _, m := range s.Macs {
		if takesJobs(m.Mode) {
			i.Dimmed = false
		}
		for _, j := range m.Jobs {
			if live(m.Mode) && running(j.State) {
				i.Jobs++
			}
			if j.State == "interrupted" && last(j).After(opened) {
				i.NeedsYou = true
			}
		}
		if slices.ContainsFunc(m.Extensions, func(e Extension) bool { return e.State == "fails" || e.State == "stopped" }) {
			i.NeedsYou = true
		}
	}
	switch {
	case i.NeedsYou:
		i.Label = "tentacles needs you"
	case i.Jobs == 1:
		i.Label = "tentacles, 1 job running"
	case i.Jobs > 1:
		i.Label = "tentacles, " + strconv.Itoa(i.Jobs) + " jobs running"
	case i.Dimmed:
		i.Label = "tentacles, no Mac to send to"
	default:
		i.Label = "tentacles, ready"
	}
	return i
}

// last is the latest moment a job is known to have run: its end, or without
// one its start.
func last(j Job) time.Time {
	if j.Ended != nil {
		return *j.Ended
	}
	return j.Started
}

func updateOut(u Update) bool {
	return u.Latest != "" && (u.State == "new" || u.State == "failed")
}

// Notifications are what happened between two states. since is when the app
// started: an interruption from before it is not worth bringing up again.
func Notifications(old, new State, since time.Time) []Notification {
	if !new.App.Settings.Notify {
		return nil
	}
	var out []Notification
	for _, m := range new.Macs {
		i := slices.IndexFunc(old.Macs, func(o Mac) bool { return o.Alias == m.Alias })
		// Before a first answer nothing is known, so nothing is news.
		if i >= 0 && old.Macs[i].answered {
			out = append(out, macNews(old.Macs[i], m, since)...)
		}
		// This one is news at a first answer too: jobs will fail now.
		var before []Extension
		if i >= 0 {
			before = old.Macs[i].Extensions
		}
		out = append(out, stoppedNews(before, m)...)
	}
	if u := new.App.Update; u.State == "new" && (old.App.Update.State != "new" || old.App.Update.Latest != u.Latest) {
		body := "Open tentacles to install it"
		if new.App.Settings.AutoUpdate {
			body = "Installs when no window is open"
		}
		out = append(out, Notification{ID: "update/" + u.Latest, Title: "tentacles " + u.Latest + " is out", Body: body})
	}
	return out
}

// stoppedID names the notification about software that stopped. It is sent
// again only once the software has run.
func stoppedID(alias, name string) string { return alias + "/stopped/" + name }

func stoppedNews(before []Extension, m Mac) []Notification {
	var out []Notification
	for _, e := range m.Extensions {
		if e.State != "stopped" || slices.ContainsFunc(before, func(o Extension) bool { return o.Name == e.Name && o.State == "stopped" }) {
			continue
		}
		out = append(out, Notification{ID: stoppedID(m.Alias, e.Name), Title: e.Title + " stopped on " + m.Alias,
			Body: "Jobs that need it will fail until it starts again", Button: "Details",
			Payload: payload(Show{View: "mac", Mac: m.Alias, Tab: "extensions"})})
	}
	return out
}

func macNews(old, m Mac, since time.Time) []Notification {
	var out []Notification
	note := func(id, title, body, button string, to Show) {
		to.View, to.Mac = "mac", m.Alias
		out = append(out, Notification{ID: m.Alias + "/" + id, Title: title, Body: body, Button: button, Payload: payload(to)})
	}
	var cut []Job // interrupted since the last look
	for _, j := range m.Jobs {
		was := slices.IndexFunc(old.Jobs, func(o Job) bool { return o.Name == j.Name })
		if pending(j.State) || was >= 0 && !pending(old.Jobs[was].State) {
			continue
		}
		// An interruption may have no known end, and then no length.
		took := ""
		if j.Ended != nil {
			took = duration(j.Ended.Sub(j.Started))
		}
		output := Show{Tab: "jobs", Job: j.Name}
		switch j.State {
		case "succeeded":
			body := j.Command + " in " + j.Project
			if took != "" {
				body += ", " + took
			}
			note(j.Name, "Job succeeded on "+m.Alias, body, "Output", output)
		case "failed":
			note(j.Name, "Job failed on "+m.Alias, fmt.Sprintf("%s in %s, exit code %d", j.Command, j.Project, j.ExitCode), "Output", output)
		case "interrupted":
			if !slices.ContainsFunc(old.Jobs, func(o Job) bool { return sameStop(o, j) }) {
				cut = append(cut, j)
			}
		}
	}
	// One stop is said once, however many jobs it took.
	if len(cut) > 0 {
		j := cut[0]
		what, after := "It stopped", ""
		switch j.Cause {
		case "lid":
			what = "Its lid was opened"
		case "charger":
			what = "Its charger was unplugged"
		}
		switch {
		case len(cut) > 1 && j.Cause == "":
			after = fmt.Sprintf(" with %d jobs running", len(cut))
		case len(cut) > 1:
			after = fmt.Sprintf(" and %d jobs stopped", len(cut))
		case j.Ended != nil:
			after = " after " + duration(j.Ended.Sub(j.Started)) + " of " + j.Command
		default:
			after = " while " + j.Command + " was running"
		}
		note(j.Name, m.Alias+" stopped, and so did your job", what+after, "Details", Show{Tab: "overview"})
	}
	if old.Mode != "working" && m.Mode == "working" {
		// The newest interrupted job, already known as such. Others may be newer.
		i := slices.IndexFunc(m.Jobs, func(j Job) bool { return j.State == "interrupted" })
		if i >= 0 && last(m.Jobs[i]).After(since) &&
			slices.ContainsFunc(old.Jobs, func(o Job) bool { return o.Name == m.Jobs[i].Name && o.State == "interrupted" }) {
			j := m.Jobs[i]
			note(j.Name+"/again", m.Alias+" is working again", "You can run "+j.Command+" once more", "Run again",
				Show{Tab: "jobs", Job: j.Name, Dialog: "newjob"})
		}
	}
	// The guard restarts during an update.
	if old.Mode != "unprotected" && m.Mode == "unprotected" && m.VersionState != "updating" {
		note("unprotected", m.Alias+" is unprotected", "Its guard stopped answering. New jobs are blocked", "Repair",
			Show{Tab: "overview", Dialog: "repair"})
	}
	return out
}

// sameStop says whether two interrupted jobs were stopped together, the second
// one only written down later.
func sameStop(told, j Job) bool {
	return told.State == "interrupted" && told.Name != j.Name && told.Cause == j.Cause &&
		told.Ended != nil && j.Ended != nil && told.Ended.Sub(*j.Ended).Abs() < time.Minute
}

func payload(s Show) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func parsePayload(p string) (Show, bool) {
	var s Show
	return s, json.Unmarshal([]byte(p), &s) == nil && s.View != ""
}

// duration is "less than a minute", "14 min", "1 h 48 min" or "2 days, 4 hours".
func duration(d time.Duration) string {
	plural := func(n int, word string) string {
		if n == 1 {
			return "1 " + word
		}
		return strconv.Itoa(n) + " " + word + "s"
	}
	min := int(d / time.Minute)
	switch hours := min / 60; {
	case min < 1:
		return "less than a minute"
	case hours == 0:
		return fmt.Sprintf("%d min", min)
	case hours < 24:
		return strings.TrimSuffix(fmt.Sprintf("%d h %d min", hours, min%60), " 0 min")
	case hours%24 == 0:
		return plural(hours/24, "day")
	default:
		return plural(hours/24, "day") + ", " + plural(hours%24, "hour")
	}
}

// versionState compares the version of a Mac with the app's. A dev build is
// never older than anything, and a newer Mac counts as current.
func versionState(app, mac string) string {
	mac = strings.TrimPrefix(mac, "v")
	switch {
	case mac == "":
		return "unknown"
	case older(mac, app):
		return "old"
	}
	return "current"
}

// older compares semantic versions; one that does not parse is never older,
// and nothing is older than it.
func older(a, b string) bool {
	x, xpre, ok1 := semver(a)
	y, ypre, ok2 := semver(b)
	if !ok1 || !ok2 {
		return false
	}
	if c := slices.Compare(x, y); c != 0 {
		return c < 0
	}
	return xpre != "" && (ypre == "" || xpre < ypre)
}

func semver(v string) (parts []int, pre string, ok bool) {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "+")
	v, pre, _ = strings.Cut(v, "-")
	for _, s := range strings.Split(v, ".") {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, "", false
		}
		parts = append(parts, n)
	}
	return parts, pre, len(parts) == 3
}

// loginAllowed is true for an installed app: a login item made by any other
// copy would open that one.
func loginAllowed(exe, home string, isolated bool) bool {
	return !isolated && (strings.HasPrefix(exe, "/Applications/") || strings.HasPrefix(exe, home+"/Applications/"))
}
