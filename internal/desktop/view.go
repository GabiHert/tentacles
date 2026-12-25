package desktop

// How a report becomes what the screens show.

import (
	"os"
	"slices"
	"strings"

	"tentacles/internal/extensions"
	homedir "tentacles/internal/home"
	"tentacles/internal/report"
)

// tilde shortens a folder of the home folder.
func tilde(path string) string {
	home, err := homedir.Dir()
	if rest, ok := strings.CutPrefix(path, home); err == nil && home != "" && ok && (rest == "" || rest[0] == os.PathSeparator) {
		return "~" + rest
	}
	return path
}

func jobsOf(all []report.Job, projects map[string]string) []Job {
	out := []Job{}
	for _, j := range all {
		job := Job{Name: j.Name, Command: j.Text(), Project: j.Project, State: j.State, ExitCode: j.ExitCode,
			Cause: j.Cause, Started: j.Started}
		if !j.Ended.IsZero() {
			ended := j.Ended
			job.Ended = &ended
		}
		if !j.Queued.IsZero() {
			queued := j.Queued
			job.Queued = &queued
		}
		job.Why, job.OwnFolder = j.Why, j.OwnFolder
		job.Image, job.Keep, job.MemoryGB = j.Image, j.Keep, j.MemoryGB
		if dir := projects[j.Project]; dir != "" {
			job.Folder = tilde(dir)
		}
		out = append(out, job)
	}
	return out
}

func jobIs(jobs []Job, name, state string) bool {
	return slices.ContainsFunc(jobs, func(j Job) bool { return j.Name == name && j.State == state })
}

func statsOf(s *report.Stats) *Stats {
	if s == nil {
		return nil
	}
	return &Stats{CPUPercent: s.CPUPercent, Cores: s.Cores, MemoryUsed: s.MemoryUsed, MemoryTotal: s.MemoryTotal,
		DiskUsed: s.DiskUsed, DiskLimit: s.DiskLimit, DiskTotal: s.DiskTotal, UptimeSeconds: s.UptimeSeconds,
		// The screens read lists, never null.
		CPUHistory: append([]float64{}, s.CPUHistory...), MemoryHistory: append([]float64{}, s.MemoryHistory...)}
}

// view is a Mac as shown: what it last said, and what is being done to it.
func (s *Service) view(m *machine) Mac {
	v := m.last
	v.Alias, v.Default = m.alias, m.alias == s.primary
	v.Jobs = slices.Clone(v.Jobs)
	for i, j := range v.Jobs {
		// A waiting one leaves the line at once, and never counts as running.
		if (j.State == "running" || j.State == "paused") && m.cancelling[j.Name] {
			v.Jobs[i].State = "cancelling"
		}
	}
	switch {
	case m.updating:
		v.VersionState = "updating"
	case m.updateFailed:
		v.VersionState = "failed"
	}
	v.Extensions = s.extensionsOf(m)
	return v
}

// builtin is how the extensions that come with tentacles are named.
var builtin = []Extension{
	{Name: "orbstack", Title: "OrbStack", Description: "Runs containers, up to 4 GB of memory"},
	{Name: "claude-code", Title: "Claude Code", Description: "Answers questions about this Mac"},
	{Name: "disk-limit", Title: "Disk limit", Description: "Caps what jobs may store at 20 GB"},
}

// known are the extensions there are: the built-in ones, then the user's own.
func known(catalog []extensions.Extension) []Extension {
	var out, own []Extension
	for _, b := range builtin {
		i := slices.IndexFunc(catalog, func(e extensions.Extension) bool { return e.Name == b.Name })
		if i < 0 || !catalog[i].Own { // the user's own wins over a built-in one
			out = append(out, b)
		}
	}
	for _, e := range catalog {
		if e.Own {
			own = append(own, Extension{Name: e.Name, Title: e.Name, Description: yours(e.Description), Own: true})
		}
	}
	return append(out, own...)
}

func yours(description string) string {
	if description == "" {
		return "Your extension"
	}
	r := []rune(description)
	return "Your extension, " + strings.ToLower(string(r[0])) + string(r[1:])
}

func (s *Service) extensionsOf(m *machine) []Extension {
	all := known(s.catalog)
	for _, name := range m.installed { // one that only that Mac has
		if !slices.ContainsFunc(all, func(e Extension) bool { return e.Name == name }) {
			all = append(all, Extension{Name: name, Title: name, Description: yours(""), Own: true})
		}
	}
	for i := range all {
		e := &all[i]
		installed := slices.Contains(m.installed, e.Name)
		check := m.checks[e.Name]
		switch {
		case check == "installing":
			e.State, e.Log = check, m.logs[e.Name]
		// Only where jobs run: a stopped Mac has all of it stopped by design.
		case installed && check != "checking" && takesJobs(m.last.Mode) && slices.Contains(m.stopped, e.Name):
			e.State = "stopped"
			if check == "fails" { // why it did not start
				e.Log = m.logs[e.Name]
			}
		case check == "fails":
			// A failed install leaves it out of the report, and still shows.
			e.State, e.Log = check, m.logs[e.Name]
		case !installed:
			e.State = "none"
		case check != "":
			e.State = check
		default:
			e.State = "unknown"
		}
	}
	return all
}
