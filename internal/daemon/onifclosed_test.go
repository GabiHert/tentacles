package daemon

import (
	"errors"
	"testing"

	"tentacles/internal/policy"
	"tentacles/internal/sensors"
)

// once answers one reading and then another, as a lid opened right after it.
type once struct {
	*fake
	reads int
}

func (o *once) Read() (sensors.Reading, error) {
	o.reads++
	r, err := o.fake.Read()
	o.fake.r.LidClosed = false
	return r, err
}

func inMaintenance(t *testing.T) (*Daemon, *fake) {
	d, f, _ := setup(t)
	f.r = sensors.Reading{LidClosed: true, OnAC: true, SleepDisabled: true}
	if _, err := d.Off(); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	return d, f
}

func TestOnIfClosedActsOnTheReadingItChecked(t *testing.T) {
	d, f := inMaintenance(t)
	o := &once{fake: f}
	d.Sys = o
	s, err := d.OnIfClosed()
	if err != nil || s.Mode != policy.Working || o.reads != 1 || !s.MaintenanceUntil.IsZero() {
		t.Fatal(s, err, o.reads)
	}
	f.expect(t)
}

func TestOnIfClosedChangesNothing(t *testing.T) {
	for name, break_ := range map[string]func(*fake){
		"lid open":     func(f *fake) { f.r.LidClosed = false },
		"sensors fail": func(f *fake) { f.readErr = errors.New("no sensor") },
	} {
		d, f := inMaintenance(t)
		before, _ := d.Status()
		break_(f)
		for range maxFailures + 1 { // not counted as failed readings either
			s, err := d.OnIfClosed()
			if !errors.Is(err, ErrLidOpen) || s.Mode != policy.Maintenance || s.MaintenanceUntil != before.MaintenanceUntil || d.failures != 0 {
				t.Fatal(name, s, err)
			}
		}
		f.expect(t)
		saved, err := readState(d.StatePath)
		if err != nil || !saved.MaintenanceUntil.Equal(before.MaintenanceUntil) {
			t.Fatal(name, saved, err)
		}
	}
}
