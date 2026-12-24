// Package report is what a borrowed Mac tells the Mac that uses it: the
// daemon's status, the jobs and what is installed. The daemon and the other
// side share these types, so it stays free of cgo and of the network.
package report

import (
	"time"

	"tentacles/internal/policy"
)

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
