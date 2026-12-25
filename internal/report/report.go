// Package report is what a borrowed Mac tells the Mac that uses it: the
// daemon's status, the jobs and what is installed. The daemon and the other
// side share these types, so it stays free of cgo and of the network.
package report

import (
	"path/filepath"
	"strings"
	"time"

	"tentacles/internal/policy"
)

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
	// Image is of a container job, and Keep keeps its container.
	Image string `json:"image,omitempty"`
	Keep  bool   `json:"keep,omitempty"`
	// MemoryGB is what was asked for; 0 when the Mac guessed.
	MemoryGB float64 `json:"memory_gb,omitempty"`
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

// Status is what the daemon answers.
type Status struct {
	Mode             policy.Mode `json:"mode"`
	LidClosed        bool        `json:"lid_closed"`
	OnAC             bool        `json:"on_ac"`
	MaintenanceUntil time.Time   `json:"maintenance_until,omitzero"`
	SensorError      string      `json:"sensor_error,omitempty"`
	Stats            *Stats      `json:"stats,omitempty"` // missing until the first sample
	Version          string      `json:"version,omitempty"`
	Stops            []Stop      `json:"stops,omitempty"` // oldest first
}

// Stats is how busy the Mac is. Sizes are in bytes.
type Stats struct {
	CPUPercent    float64 `json:"cpu_percent"` // of all cores together
	Cores         int     `json:"cores"`
	MemoryUsed    int64   `json:"memory_used"`
	MemoryTotal   int64   `json:"memory_total"`
	DiskUsed      int64   `json:"disk_used"`  // by jobs
	DiskLimit     int64   `json:"disk_limit"` // 0 without a limit
	DiskTotal     int64   `json:"disk_total"` // of the whole Mac
	UptimeSeconds int64   `json:"uptime_seconds"`
	// The last 10 minutes, oldest first, in percent.
	CPUHistory    []float64 `json:"cpu_history"`
	MemoryHistory []float64 `json:"memory_history"`
}

// LidOpenExit is how "tentacles on --if-closed" ends when the lid may be open
// and nothing was changed.
const LidOpenExit = 3

// MaxStops is how many stops the daemon keeps.
const MaxStops = 20

// Reservation is what "job reserve" prints: the name of a new job and where to
// send its files, inside the home folder.
type Reservation struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

// Queued is what "job queue" prints: whether the job runs, or why it waits.
type Queued struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// Folder is what "job folder" prints: where a job's results are, inside the
// home folder.
type Folder struct {
	Job    string `json:"job"`
	Folder string `json:"folder"`
}

// Stop is a time the daemon stopped the jobs.
type Stop struct {
	At    time.Time `json:"at"`
	Cause string    `json:"cause"` // lid or charger
}
