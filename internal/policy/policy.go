// Package policy decides what the daemon must do. It has no side effects.
package policy

import "time"

// MaxMaintenance is how long "tentacles off" lasts before the watch resumes.
const MaxMaintenance = time.Hour

type Mode string

const (
	Working     Mode = "working"
	Stopped     Mode = "stopped"
	Maintenance Mode = "maintenance"
)

type Input struct {
	LidClosed bool
	OnAC      bool
	// FromMac is true when that power comes from another Mac, through the
	// cable between the two.
	FromMac          bool
	Now              time.Time
	MaintenanceUntil time.Time
}

// OnCharger says whether a real charger is connected. Another Mac gives less
// power than jobs take, and from its own battery: counting it would let the
// jobs go on after the owner took the charger away.
func (in Input) OnCharger() bool { return in.OnAC && !in.FromMac }

type Decision struct {
	Mode Mode
	// KeepAwake is true whenever the charger is connected, lid open or not:
	// sleep must already be off at the moment the lid closes.
	KeepAwake bool
	// Kill is true when no job may be running.
	Kill bool
}

func Decide(in Input) Decision {
	d := Decision{KeepAwake: in.OnCharger()}
	switch {
	case in.Now.Before(in.MaintenanceUntil):
		d.Mode = Maintenance
	case in.LidClosed && in.OnCharger():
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
