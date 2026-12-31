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
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tentacles/internal/policy"
	"tentacles/internal/report"
	"tentacles/internal/sensors"
)

const (
	Interval = 2 * time.Second
	// maxFailures is how many failed readings in a row are tolerated before
	// assuming the lid is open and the charger is out.
	maxFailures = 3
	// SampleInterval is how often the Mac's load is measured.
	SampleInterval = 5 * time.Second
	maxStops       = report.MaxStops
)

// System is everything the daemon does to the Mac.
type System interface {
	Read() (sensors.Reading, error)
	SetSleepDisabled(bool) error
	SleepNow() error
	KillJobs() (int, error)
}

// Status is defined apart so that the other side can read it too.
type Status = report.Status

// Sampler measures the Mac's load. It may be slow or never answer.
type Sampler interface {
	Sample() (report.Stats, error)
}

type Daemon struct {
	Sys       System
	StatePath string
	Now       func() time.Time
	Version   string
	Sampler   Sampler // optional

	// stats is apart from mu: the sampler must never make the watch wait.
	stats     atomic.Pointer[report.Stats]
	sampleErr string // only the sampling goroutine uses it

	mu       sync.Mutex
	until    time.Time
	failures int
	status   Status
	stops    []report.Stop
	unsaved  bool // the state changed and is not written yet
}

type state struct {
	MaintenanceUntil time.Time     `json:"maintenance_until,omitzero"`
	Stops            []report.Stop `json:"stops,omitempty"`
}

// Load restores maintenance, so a restarted daemon does not end it early, and
// the history of stops.
func (d *Daemon) Load() error {
	s, err := readState(d.StatePath)
	if err != nil {
		return err
	}
	d.until = policy.ClampMaintenance(s.MaintenanceUntil, d.Now())
	d.stops = s.Stops[max(0, len(s.Stops)-maxStops):]
	return nil
}

func readState(path string) (state, error) {
	var s state
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return state{}, err
	}
	return s, nil
}

// SaveMaintenance sets the deadline and keeps the rest of the state file, so
// that installing a new version does not forget the stops.
func SaveMaintenance(path string, until time.Time) error {
	s, _ := readState(path) // a broken file is replaced
	s.MaintenanceUntil = until
	return writeState(path, s)
}

func writeState(path string, s state) error {
	b, err := json.Marshal(s)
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
	if d.Sampler != nil {
		// On its own: a slow sample must not delay a kill. It is not waited
		// for, since it may never return.
		go d.sample(ctx, d.Sampler)
	}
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

func (d *Daemon) sample(ctx context.Context, s Sampler) {
	t := time.NewTicker(SampleInterval)
	defer t.Stop()
	for {
		d.sampleOnce(s)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Daemon) sampleOnce(s Sampler) {
	// A bug in measuring must not take the watch down with it.
	defer func() {
		if p := recover(); p != nil {
			log.Printf("stats failed: %v", p)
		}
	}()
	v, err := s.Sample()
	if err != nil {
		if err.Error() != d.sampleErr {
			d.sampleErr = err.Error()
			log.Printf("stats failed: %v", err)
		}
		return
	}
	d.sampleErr = ""
	d.stats.Store(&v)
}

func (d *Daemon) Tick() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tick()
	d.flush()
}

func (d *Daemon) tick() {
	d.act(d.Sys.Read())
}

// act does what the rules say about one reading. mu is held.
func (d *Daemon) act(r sensors.Reading, err error) {
	if err != nil {
		d.failures++
		d.status.SensorError = err.Error()
		if d.failures < maxFailures {
			return
		}
		if d.failures == maxFailures {
			log.Printf("sensors failing, assuming lid open and no charger: %v", err)
		}
		r = sensors.Reading{SleepDisabled: true}
	} else {
		d.failures = 0
		d.status.SensorError = ""
	}

	now := d.Now()
	if !d.until.IsZero() && !now.Before(d.until) {
		log.Print("maintenance time is over")
		d.setMaintenance(time.Time{})
	}
	in := policy.Input{LidClosed: r.LidClosed, OnAC: r.OnAC, FromMac: r.FromMac, Now: now, MaintenanceUntil: d.until}
	dec := policy.Decide(in)
	if dec.Mode != d.status.Mode {
		log.Printf("mode: %s (lid closed=%t, on charger=%t)", dec.Mode, r.LidClosed, in.OnCharger())
	}
	// Only a stop that ends jobs counts: not starting up already stopped.
	stopped := dec.Mode == policy.Stopped && (d.status.Mode == policy.Working || d.status.Mode == policy.Maintenance)
	if stopped {
		cause := "charger"
		if !r.LidClosed {
			cause = "lid"
		}
		d.stops = append(d.stops[max(0, len(d.stops)+1-maxStops):], report.Stop{At: now, Cause: cause})
		d.unsaved = true
	}
	d.status.Mode, d.status.LidClosed, d.status.OnAC = dec.Mode, r.LidClosed, in.OnCharger()
	d.status.MaintenanceUntil = d.until

	// Turning sleep off cannot wait: the lid may close in seconds.
	if dec.KeepAwake && !r.SleepDisabled {
		if err := d.Sys.SetSleepDisabled(true); err != nil {
			log.Printf("could not turn sleep off: %v", err)
		}
	}
	if dec.Kill {
		n, err := d.Sys.KillJobs()
		if n > 0 {
			log.Printf("processes killed: %d", n)
		}
		if err != nil {
			log.Printf("error killing jobs: %v", err)
		}
	}
	if !dec.KeepAwake && r.SleepDisabled {
		if err := d.Sys.SetSleepDisabled(false); err != nil {
			log.Printf("could not turn sleep back on: %v", err)
			return
		}
		// The lid closed earlier, so macOS will not sleep on its own now.
		if r.LidClosed {
			if err := d.Sys.SleepNow(); err != nil {
				log.Printf("could not put the Mac to sleep: %v", err)
			}
		}
	}
}

// Off starts maintenance. It returns an error if the deadline was not saved,
// but maintenance is active either way.
func (d *Daemon) Off() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.setMaintenance(d.Now().Add(policy.MaxMaintenance))
	d.tick()
	err := d.flush()
	return d.snapshot(), err
}

// ErrLidOpen is why maintenance was not ended: the lid is open, or the
// sensors could not say.
var ErrLidOpen = errors.New("the lid is open, or cannot be read")

// OnIfClosed is On for someone who is not at the Mac: it ends maintenance only
// if the lid is closed, and acts on the very reading that said so, so that an
// open lid is never acted on. With the lid closed and no charger the jobs stop,
// as with On. Otherwise it changes nothing.
func (d *Daemon) OnIfClosed() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, err := d.Sys.Read()
	if err != nil || !r.LidClosed {
		return d.snapshot(), ErrLidOpen
	}
	d.setMaintenance(time.Time{})
	d.act(r, nil)
	err = d.flush()
	return d.snapshot(), err
}

// On ends maintenance. With the lid open, the jobs die before it returns.
func (d *Daemon) On() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.setMaintenance(time.Time{})
	d.tick()
	err := d.flush()
	return d.snapshot(), err
}

func (d *Daemon) Status() (Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snapshot(), nil
}

// snapshot is safe to read after the lock is released.
func (d *Daemon) snapshot() Status {
	s := d.status
	s.Version, s.Stats, s.Stops = d.Version, d.stats.Load(), slices.Clone(d.stops)
	return s
}

func (d *Daemon) setMaintenance(until time.Time) {
	d.until, d.unsaved = until, true
}

// flush writes the state if it changed. It is called after tick, never inside
// it: a slow disk must delay neither a kill nor giving sleep back.
func (d *Daemon) flush() error {
	if !d.unsaved {
		return nil
	}
	d.unsaved = false
	err := writeState(d.StatePath, state{d.until, d.stops})
	if err != nil {
		log.Printf("could not save the state: %v", err)
	}
	return err
}
