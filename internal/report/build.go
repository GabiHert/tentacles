package report

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tentacles/internal/jobs"
)

// stopWindow is how close to a stop a killed job must have ended to have been
// killed by it.
const stopWindow = 5 * time.Second

// Report is what "tentacles report" prints.
type Report struct {
	Version     string   `json:"version"`
	Status      *Status  `json:"status"` // null when the daemon did not answer
	StatusError string   `json:"status_error,omitempty"`
	Jobs        []Job    `json:"jobs"` // newest first
	Extensions  []string `json:"extensions"`
	// Stopped are the installed extensions whose software is not running.
	Stopped []string `json:"stopped"`
	// Unsure are those that could not tell, this time.
	Unsure []string `json:"unsure"`
	Claude Claude   `json:"claude"`
}

type Job struct {
	Name    string   `json:"name"`
	Project string   `json:"project"`
	Command []string `json:"command"`
	// State is waiting, running, paused, cancelling, cancelled, succeeded,
	// failed or interrupted.
	State    string    `json:"state"`
	ExitCode int       `json:"exit_code"`
	Cause    string    `json:"cause,omitempty"` // of an interruption: lid or charger
	Started  time.Time `json:"started,omitzero"`
	Ended    time.Time `json:"ended,omitzero"`
	Why      string    `json:"why,omitempty"` // it waits or is paused
	Queued   time.Time `json:"queued,omitzero"`
	// OwnFolder is true when its results are in a copy of its own.
	OwnFolder bool `json:"own_folder,omitempty"`
}

// Text is the command as the person typed it.
func (j Job) Text() string {
	if c := j.Command; len(c) == 3 && c[1] == "-c" && (filepath.Base(c[0]) == "sh" || filepath.Base(c[0]) == "zsh") {
		return c[2]
	}
	return strings.Join(j.Command, " ")
}

type Claude struct {
	Installed bool `json:"installed"`
	SignedIn  bool `json:"signed_in"`
}

// Source is where a report comes from.
type Source struct {
	Version string
	Home    string // the job user's
	Status  func() (Status, error)
	// ClaudeDirs are where Claude Code may be; empty means where installers
	// put it.
	ClaudeDirs []string
}

// Build gathers the report on the borrowed Mac.
func Build(src Source) (Report, error) {
	r := Report{Version: src.Version, Jobs: []Job{}, Extensions: []string{}, Stopped: []string{}, Unsure: []string{}}
	var stops []Stop
	if s, err := src.Status(); err != nil {
		r.StatusError = err.Error()
	} else {
		r.Status, stops = &s, s.Stops
	}

	dir := filepath.Join(src.Home, ".tentacles")
	all, err := jobs.Store{Dir: dir}.List()
	if err != nil {
		return r, err
	}
	for _, j := range all {
		r.Jobs = append(r.Jobs, describe(j, stops, r.Status != nil))
	}

	scripts := filepath.Join(dir, "extensions")
	files, err := os.ReadDir(scripts)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r, err
	}
	for _, f := range files {
		if name, ok := strings.CutSuffix(f.Name(), ".sh"); ok {
			r.Extensions = append(r.Extensions, name)
		}
	}

	r.Stopped, r.Unsure = stopped(src.Home, scripts, r.Extensions)

	dirs := src.ClaudeDirs
	if len(dirs) == 0 {
		dirs = []string{filepath.Join(src.Home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"}
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, "claude")); err == nil {
			r.Claude.Installed = true
		}
	}
	// Only whether the token is there: it is never read.
	_, err = os.Stat(filepath.Join(src.Home, ".config", "tentacles", "claude-token"))
	r.Claude.SignedIn = err == nil
	return r, nil
}

// QueuedAs says how a job that was just queued is doing.
func QueuedAs(j jobs.Job) Queued {
	d := describe(j, nil, true)
	return Queued{Name: d.Name, State: d.State, Why: d.Why}
}

// describe turns how the supervisor recorded a job into what happened to it.
// stops are oldest first, and known is false when the daemon did not give them.
func describe(j jobs.Job, stops []Stop, known bool) Job {
	out := Job{Name: j.Name, Project: j.Project, Command: j.Command, State: j.Result, Started: j.Started, Ended: j.Ended,
		Why: j.Why, Queued: j.Queued, OwnFolder: j.Copy}
	// Only the last stops are kept. For a job older than them, what stopped it
	// is unknown, and must not be guessed from a newer one.
	forgotten := func(t time.Time) bool {
		return !known || len(stops) >= MaxStops && stops[0].At.After(t)
	}
	switch {
	case j.Result == "running":
		switch {
		case j.Cancelling:
			out.State = "cancelling"
		case j.Paused:
			out.State = "paused"
		}
	// 137 is how a shell reports that its child was killed, before it is too.
	case j.Result == "killed" || j.Result == "failed (exit code 137)":
		out.State, out.ExitCode = "failed", 128+9
		for _, s := range stops {
			if j.Ended.Sub(s.At).Abs() <= stopWindow {
				out.State, out.ExitCode, out.Cause = "interrupted", 0, s.Cause
				return out
			}
		}
		// An exit of 137 is the job's own answer: only a stop in sight changes it.
		if j.Result == "killed" && forgotten(j.Ended) {
			out.State, out.ExitCode = "interrupted", 0
		}
	case j.Result == "interrupted": // no one saw it end
		if forgotten(j.Started) {
			break
		}
		for _, s := range stops {
			if !s.At.Before(j.Started) {
				out.Ended, out.Cause = s.At, s.Cause
				break
			}
		}
	case strings.HasPrefix(j.Result, "failed"):
		out.State, out.ExitCode = "failed", 127 // it could not even start
		if code, ok := strings.CutPrefix(j.Result, "failed (exit code "); ok {
			if n, err := strconv.Atoi(strings.TrimSuffix(code, ")")); err == nil {
				out.ExitCode = n
			}
		}
	}
	return out
}
