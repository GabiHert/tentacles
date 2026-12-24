// Package policy decides what the daemon must do. It has no side effects.
package policy

import "time"

// MaxMaintenance is how long "tentacles off" lasts before the watch resumes.
const MaxMaintenance = time.Hour

type Mode string

const (
	Working     Mode = "trabalhando"
	Stopped     Mode = "parado"
	Maintenance Mode = "manutenção"
)

type Input struct {
	LidClosed        bool
	OnAC             bool
	Now              time.Time
	MaintenanceUntil time.Time
}

type Decision struct {
	Mode Mode
	// KeepAwake is true whenever the charger is connected, lid open or not:
	// sleep must already be off at the moment the lid closes.
	KeepAwake bool
	// Kill is true when no job may be running.
	Kill bool
}

func Decide(in Input) Decision {
	d := Decision{KeepAwake: in.OnAC}
	switch {
	case in.Now.Before(in.MaintenanceUntil):
		d.Mode = Maintenance
	case in.LidClosed && in.OnAC:
		d.Mode = Working
	default:
		d.Mode = Stopped
		d.Kill = true
	}
	return d
}

// ClampMaintenance keeps a stored deadline from lasting longer than allowed,
// for example after the clock was moved back.
func ClampMaintenance(until, now time.Time) time.Time {
	if limit := now.Add(MaxMaintenance); until.After(limit) {
		return limit
	}
	return until
}
