// Package daemon runs the watch loop that protects the Mac's owner.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tentacles/internal/policy"
	"tentacles/internal/sensors"
)

const (
	Interval = 2 * time.Second
	// maxFailures is how many failed readings in a row are tolerated before
	// assuming the lid is open and the charger is out.
	maxFailures = 3
)

// System is everything the daemon does to the Mac.
type System interface {
	Read() (sensors.Reading, error)
	SetSleepDisabled(bool) error
	SleepNow() error
	KillJobs() (int, error)
}

type Status struct {
	Mode             policy.Mode `json:"mode"`
	LidClosed        bool        `json:"lid_closed"`
	OnAC             bool        `json:"on_ac"`
	MaintenanceUntil time.Time   `json:"maintenance_until,omitzero"`
	SensorError      string      `json:"sensor_error,omitempty"`
}

type Daemon struct {
	Sys       System
	StatePath string
	Now       func() time.Time

	mu       sync.Mutex
	until    time.Time
	failures int
	status   Status
}

type state struct {
	MaintenanceUntil time.Time `json:"maintenance_until,omitzero"`
}

// Load restores maintenance, so a restarted daemon does not end it early.
func (d *Daemon) Load() error {
	b, err := os.ReadFile(d.StatePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var s state
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	d.until = policy.ClampMaintenance(s.MaintenanceUntil, d.Now())
	return nil
}

func SaveMaintenance(path string, until time.Time) error {
	b, err := json.Marshal(state{until})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (d *Daemon) Run(ctx context.Context) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		d.Tick()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Daemon) Tick() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tick()
}

func (d *Daemon) tick() {
	r, err := d.Sys.Read()
	if err != nil {
		d.failures++
		d.status.SensorError = err.Error()
		if d.failures < maxFailures {
			return
		}
		if d.failures == maxFailures {
			log.Printf("sensores falhando, assumindo tampa aberta e sem carregador: %v", err)
		}
		r = sensors.Reading{SleepDisabled: true}
	} else {
		d.failures = 0
		d.status.SensorError = ""
	}

	now := d.Now()
	if !d.until.IsZero() && !now.Before(d.until) {
		log.Print("o prazo da manutenção acabou")
		d.setMaintenance(time.Time{})
	}
	dec := policy.Decide(policy.Input{
		LidClosed: r.LidClosed, OnAC: r.OnAC, Now: now, MaintenanceUntil: d.until,
	})
	if dec.Mode != d.status.Mode {
		log.Printf("modo: %s (tampa fechada=%t, tomada=%t)", dec.Mode, r.LidClosed, r.OnAC)
	}
	d.status.Mode, d.status.LidClosed, d.status.OnAC = dec.Mode, r.LidClosed, r.OnAC
	d.status.MaintenanceUntil = d.until

	// Turning sleep off cannot wait: the lid may close in seconds.
	if dec.KeepAwake && !r.SleepDisabled {
		if err := d.Sys.SetSleepDisabled(true); err != nil {
			log.Printf("não consegui desligar o sono: %v", err)
		}
	}
	if dec.Kill {
		n, err := d.Sys.KillJobs()
		if n > 0 {
			log.Printf("processos mortos: %d", n)
		}
		if err != nil {
			log.Printf("erro ao matar os jobs: %v", err)
		}
	}
	if !dec.KeepAwake && r.SleepDisabled {
		if err := d.Sys.SetSleepDisabled(false); err != nil {
			log.Printf("não consegui religar o sono: %v", err)
			return
		}
		// The lid closed earlier, so macOS will not sleep on its own now.
		if r.LidClosed {
			if err := d.Sys.SleepNow(); err != nil {
				log.Printf("não consegui pôr o Mac para dormir: %v", err)
			}
		}
	}
}

// Off starts maintenance. It returns an error if the deadline was not saved,
// but maintenance is active either way.
func (d *Daemon) Off() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	err := d.setMaintenance(d.Now().Add(policy.MaxMaintenance))
	d.tick()
	return d.status, err
}

// On ends maintenance. With the lid open, the jobs die before it returns.
func (d *Daemon) On() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	err := d.setMaintenance(time.Time{})
	d.tick()
	return d.status, err
}

func (d *Daemon) Status() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status, nil
}

func (d *Daemon) setMaintenance(until time.Time) error {
	d.until = until
	err := SaveMaintenance(d.StatePath, until)
	if err != nil {
		log.Printf("não consegui salvar o estado: %v", err)
	}
	return err
}
