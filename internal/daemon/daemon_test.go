package daemon

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tentacles/internal/policy"
	"tentacles/internal/sensors"
)

type fake struct {
	r       sensors.Reading
	readErr error
	calls   []string
}

func (f *fake) Read() (sensors.Reading, error) { return f.r, f.readErr }
func (f *fake) SetSleepDisabled(on bool) error {
	f.r.SleepDisabled = on
	if on {
		f.calls = append(f.calls, "awake")
	} else {
		f.calls = append(f.calls, "sleep on")
	}
	return nil
}
func (f *fake) SleepNow() error        { f.calls = append(f.calls, "sleep now"); return nil }
func (f *fake) KillJobs() (int, error) { f.calls = append(f.calls, "kill"); return 1, nil }

func (f *fake) expect(t *testing.T, want ...string) {
	t.Helper()
	if len(f.calls)+len(want) > 0 && !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("got %v, want %v", f.calls, want)
	}
	f.calls = nil
}

func setup(t *testing.T) (*Daemon, *fake, *time.Time) {
	now := time.Unix(1_800_000_000, 0)
	f := &fake{}
	d := &Daemon{Sys: f, StatePath: filepath.Join(t.TempDir(), "s", "state.json"), Now: func() time.Time { return now }}
	return d, f, &now
}

// The owner takes the charger, and the cable to the other Mac stays.
func TestTheOtherMacIsNoCharger(t *testing.T) {
	d, f, _ := setup(t)
	f.r = sensors.Reading{LidClosed: true, OnAC: true, SleepDisabled: true}
	d.Tick()
	f.expect(t)
	f.r.FromMac = true
	d.Tick()
	f.expect(t, "kill", "sleep on", "sleep now")
	s, _ := d.Status()
	if s.Mode != policy.Stopped || s.OnAC || len(s.Stops) != 1 || s.Stops[0].Cause != "charger" {
		t.Fatalf("%+v", s)
	}
}

func TestDailyRoutine(t *testing.T) {
	d, f, _ := setup(t)
	f.r = sensors.Reading{LidClosed: true}
	d.Tick() // asleep in the bag, on battery
	f.expect(t, "kill")
	f.r.LidClosed, f.r.OnAC = false, true
	d.Tick() // charger in, lid opened for a moment: sleep goes off first
	f.expect(t, "awake", "kill")
	f.r.LidClosed = true
	d.Tick() // lid closed: jobs may run
	f.expect(t)
	f.r.LidClosed = false
	d.Tick() // she opens it
	f.expect(t, "kill")
}

func TestUnplugWithLidClosed(t *testing.T) {
	d, f, _ := setup(t)
	f.r = sensors.Reading{LidClosed: true, SleepDisabled: true}
	d.Tick()
	f.expect(t, "kill", "sleep on", "sleep now")
	d.Tick() // must not force sleep again
	f.expect(t, "kill")
}

func TestMaintenance(t *testing.T) {
	d, f, now := setup(t)
	f.r = sensors.Reading{OnAC: true, SleepDisabled: true}
	if s, err := d.Off(); err != nil || s.Mode != policy.Maintenance {
		t.Fatal(s, err)
	}
	f.expect(t)

	// A restarted daemon keeps the deadline.
	d2 := &Daemon{Sys: f, StatePath: d.StatePath, Now: d.Now}
	if err := d2.Load(); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(59 * time.Minute)
	d2.Tick()
	f.expect(t)
	*now = now.Add(time.Minute)
	d2.Tick()
	f.expect(t, "kill")

	d2.Off()
	f.expect(t)
	if s, _ := d2.On(); s.Mode != policy.Stopped {
		t.Fatal(s)
	}
	f.expect(t, "kill")
}

func TestMaintenanceOnBatteryRestoresSleep(t *testing.T) {
	d, f, _ := setup(t)
	f.r = sensors.Reading{SleepDisabled: true}
	d.Off()
	f.expect(t, "sleep on")
}

func TestSensorFailureIsSafe(t *testing.T) {
	d, f, _ := setup(t)
	f.readErr = errors.New("x")
	d.Tick()
	d.Tick()
	f.expect(t)
	d.Tick()
	f.expect(t, "kill", "sleep on")
	f.readErr, f.r = nil, sensors.Reading{LidClosed: true, OnAC: true, SleepDisabled: true}
	d.Tick()
	f.expect(t)
}
