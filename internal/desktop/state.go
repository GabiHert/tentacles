// Package desktop is the menu bar app without its windows: what it knows
// about the Macs, and the actions a person can take. The popover and the
// window call it over HTTP, inside the app and in tests alike.
package desktop

import (
	"encoding/json"
	"time"
)

// State is everything the popover and the window show.
type State struct {
	Rev     int64     `json:"rev"`
	Now     time.Time `json:"now"`
	Offline bool      `json:"offline"` // this Mac has no network
	App     App       `json:"app"`
	// UselessCable is a cable to another Mac that makes no network.
	UselessCable bool   `json:"uselessCable,omitempty"`
	Macs         []Mac  `json:"macs"`
	Claude       Claude `json:"claude"`
	Setup        *Setup `json:"setup,omitempty"` // while a Mac is being added
	// Show tells the window where to go, after a click in the popover or on a
	// notification. It changes only when Show.ID does.
	Show Show `json:"show"`
}

type Show struct {
	ID   int64  `json:"id"`
	View string `json:"view"` // mac, claude, setup
	Mac  string `json:"mac,omitempty"`
	Tab  string `json:"tab,omitempty"` // overview, jobs, extensions, settings
	Job  string `json:"job,omitempty"`
	// Dialog opens a dialog there: newjob (run Job again), repair.
	Dialog string `json:"dialog,omitempty"`
}

type App struct {
	Version  string   `json:"version"`
	Update   Update   `json:"update"`
	Settings Settings `json:"settings"`
}

type Update struct {
	// State is current, checking, new, downloading, updated or failed.
	State     string     `json:"state"`
	Latest    string     `json:"latest,omitempty"` // without the v
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	// Error says why it failed: signature, network or other.
	Error string `json:"error,omitempty"`
}

type Settings struct {
	AutoUpdate  bool `json:"autoUpdate"`
	OpenAtLogin bool `json:"openAtLogin"`
	Notify      bool `json:"notify"`
	// NotifyBlocked is true when macOS does not allow notifications.
	NotifyBlocked bool `json:"notifyBlocked"`
}

type Mac struct {
	Alias   string `json:"alias"`
	User    string `json:"user"`
	Address string `json:"address"` // without the user
	Default bool   `json:"default"`
	// Mode is working, maintenance, stopped, noanswer, checking, unprotected,
	// outdated (its tentacles is too old to report) or keychanged (its SSH key
	// is not the one this Mac trusts).
	Mode             string     `json:"mode"`
	LidClosed        bool       `json:"lidClosed"`
	OnCharger        bool       `json:"onCharger"`
	MaintenanceUntil *time.Time `json:"maintenanceUntil,omitempty"`
	// Connection is how it last answered: cable, wifi or network, which is
	// neither for sure. Empty while it does not answer.
	Connection string     `json:"connection,omitempty"`
	LastSeen   *time.Time `json:"lastSeen,omitempty"`

	Version string `json:"version,omitempty"` // without the v; empty if unknown
	// VersionState is unknown, current, old, updating or failed.
	VersionState string `json:"versionState"`

	Stats      *Stats      `json:"stats,omitempty"`
	Jobs       []Job       `json:"jobs"` // newest first
	Extensions []Extension `json:"extensions"`

	ClaudeInstalled bool `json:"claudeInstalled"`
	ClaudeSignedIn  bool `json:"claudeSignedIn"`

	// answered is that it reported since it was listed. LastSeen may be
	// remembered from before, and what a first report holds is not news.
	answered bool
}

type Stats struct {
	CPUPercent    float64 `json:"cpuPercent"` // of all cores together
	Cores         int     `json:"cores"`
	MemoryUsed    int64   `json:"memoryUsed"` // bytes
	MemoryTotal   int64   `json:"memoryTotal"`
	DiskUsed      int64   `json:"diskUsed"`  // by jobs
	DiskLimit     int64   `json:"diskLimit"` // 0 without a limit
	DiskTotal     int64   `json:"diskTotal"` // of the whole Mac
	UptimeSeconds int64   `json:"uptimeSeconds"`
	// The last 10 minutes, oldest first, in percent.
	CPUHistory    []float64 `json:"cpuHistory"`
	MemoryHistory []float64 `json:"memoryHistory"`
}

type Job struct {
	Name    string `json:"name"`
	Command string `json:"command"` // as the person typed it
	Project string `json:"project"`
	// State is waiting, running, paused, cancelling, cancelled, succeeded,
	// failed or interrupted.
	State    string `json:"state"`
	ExitCode int    `json:"exitCode"`
	// Cause of an interruption: lid, charger or empty when unknown.
	Cause   string     `json:"cause,omitempty"`
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended,omitempty"`
	// Folder is the project on this Mac, with ~ for the home folder. Empty
	// when the job was not started from this Mac.
	Folder string `json:"folder,omitempty"`
	// Why it waits or is paused: a sentence without its full stop.
	Why    string     `json:"why,omitempty"`
	Queued *time.Time `json:"queued,omitempty"`
	// OwnFolder is true when its results are in a copy of its own.
	OwnFolder bool `json:"ownFolder,omitempty"`
	// Image is of a container job; Keep and MemoryGB are what it was started
	// with, for "Run again".
	Image    string  `json:"image,omitempty"`
	Keep     bool    `json:"keep,omitempty"`
	MemoryGB float64 `json:"memoryGB,omitempty"`
}

// MarshalJSON sends the start of a job that waits as empty, not as year one.
func (j Job) MarshalJSON() ([]byte, error) {
	type plain Job
	started := ""
	if !j.Started.IsZero() {
		started = j.Started.Format(time.RFC3339Nano)
	}
	return json.Marshal(struct {
		plain
		Started string `json:"started"`
	}{plain(j), started})
}

type Extension struct {
	Name        string `json:"name"`  // orbstack
	Title       string `json:"title"` // OrbStack
	Description string `json:"description"`
	Own         bool   `json:"own"`
	// State is unknown, ok, fails, none, checking, installing or stopped: its
	// software is not running on a Mac that takes jobs.
	State string `json:"state"`
	Log   string `json:"log,omitempty"` // the end of what it printed
}

type Claude struct {
	// Desktop is off, restart, on, testing, moved, bad or missing.
	Desktop string `json:"desktop"`
	// Code is off, on or missing.
	Code string `json:"code"`
	// Config is the JSON another app needs.
	Config string `json:"config"`
}

type Setup struct {
	// Step is verify, changed, preparing, software, installing or done.
	Step        string `json:"step"`
	Alias       string `json:"alias"`
	User        string `json:"user"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint,omitempty"` // SHA256:…
	Known       bool   `json:"known"`                 // this Mac already trusts that key
	// Items are the parts of preparing and installing, in order.
	Items []SetupItem `json:"items"`
}

type SetupItem struct {
	ID string `json:"id"` // key, access, guard, or the extension's name
	// State is waiting, working, done or failed.
	State string `json:"state"`
	// Error is a code for a failed item: connection, space, download or other.
	Error  string `json:"error,omitempty"`
	Detail string `json:"detail,omitempty"` // the last line it printed
}

// Error is what an action answers when it fails. The window has the words for
// every code; Message is for codes it does not know.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }
