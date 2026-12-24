package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tentacles/internal/report"
	"tentacles/internal/sensors"
)

type samplerFunc func() (report.Stats, error)

func (f samplerFunc) Sample() (report.Stats, error) { return f() }

type killed struct {
	fake
	kills chan struct{}
}

func (k *killed) KillJobs() (int, error) {
	select {
	case k.kills <- struct{}{}:
	default:
	}
	return 1, nil
}

func within(t *testing.T, c <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

func TestBlockedSamplerDoesNotDelayTheWatch(t *testing.T) {
	d, _, _ := setup(t)
	sys := &killed{kills: make(chan struct{}, 1)} // lid open, no charger
	d.Sys = sys
	entered, release := make(chan struct{}), make(chan struct{})
	d.Sampler = samplerFunc(func() (report.Stats, error) {
		close(entered)
		<-release
		return report.Stats{}, errors.New("done")
	})
	ctx, stop := context.WithCancel(t.Context())
	ran := make(chan struct{})
	go func() { d.Run(ctx); close(ran) }()
	defer func() { stop(); <-ran; close(release) }()

	within(t, entered, "not sampling")
	within(t, sys.kills, "Run did not kill")
	select {
	case <-sys.kills:
	default:
	}
	done := make(chan struct{})
	var s Status
	go func() {
		d.Tick()
		s, _ = d.Status()
		close(done)
	}()
	within(t, done, "the watch waits for the sampler")
	within(t, sys.kills, "Tick did not kill")
	if s.Stats != nil {
		t.Fatal("stats before the first sample", s.Stats)
	}
}

func TestStatusCarriesStatsAndVersion(t *testing.T) {
	d, f, _ := setup(t)
	f.r = sensors.Reading{LidClosed: true, OnAC: true, SleepDisabled: true}
	d.Version = "v9"
	d.Tick()
	s, _ := d.Status()
	b, _ := json.Marshal(s)
	var m map[string]any
	json.Unmarshal(b, &m)
	if _, has := m["stats"]; has || m["version"] != "v9" {
		t.Fatal(string(b))
	}
	d.sampleOnce(samplerFunc(func() (report.Stats, error) { return report.Stats{Cores: 8}, nil }))
	d.sampleOnce(samplerFunc(func() (report.Stats, error) { return report.Stats{}, errors.New("x") }))
	d.sampleOnce(samplerFunc(func() (report.Stats, error) { panic("a bug in the sampler") }))
	if s, _ = d.Status(); s.Stats == nil || s.Stats.Cores != 8 {
		t.Fatal(s.Stats)
	}
}

// step moves the lid and the charger and ticks.
func step(d *Daemon, f *fake, now *time.Time, lidClosed, onAC bool) Status {
	*now = now.Add(time.Minute)
	f.r.LidClosed, f.r.OnAC = lidClosed, onAC
	d.Tick()
	s, _ := d.Status()
	return s
}

func causes(s Status) (c []string) {
	for _, x := range s.Stops {
		c = append(c, x.Cause)
	}
	return c
}

func TestStopHistory(t *testing.T) {
	d, f, now := setup(t)
	// Starting stopped is not a stop: nothing was allowed before.
	if s := step(d, f, now, false, false); len(s.Stops) != 0 {
		t.Fatal(s.Stops)
	}
	step(d, f, now, true, true)
	s := step(d, f, now, false, true)
	if len(s.Stops) != 1 || s.Stops[0].Cause != "lid" || !s.Stops[0].At.Equal(*now) {
		t.Fatal(s.Stops)
	}
	if s = step(d, f, now, false, false); len(s.Stops) != 1 {
		t.Fatal("stayed stopped", s.Stops)
	}
	step(d, f, now, true, true)
	if s = step(d, f, now, true, false); len(s.Stops) != 2 || s.Stops[1].Cause != "charger" {
		t.Fatal(causes(s))
	}
	// From maintenance too.
	f.r.LidClosed, f.r.OnAC = false, true
	d.Off()
	if s, _ = d.On(); len(s.Stops) != 3 || s.Stops[2].Cause != "lid" {
		t.Fatal(causes(s))
	}

	// A restarted daemon, and a reinstall, keep the history.
	if err := SaveMaintenance(d.StatePath, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	d2 := &Daemon{Sys: f, StatePath: d.StatePath, Now: d.Now}
	if err := d2.Load(); err != nil {
		t.Fatal(err)
	}
	if s, _ = d2.Status(); len(s.Stops) != 3 {
		t.Fatal(s.Stops)
	}

	// The last 20 only, and a status already given does not change.
	old := s
	for range 25 {
		step(d, f, now, true, true)
		s = step(d, f, now, false, true)
	}
	if len(s.Stops) != 20 || !s.Stops[19].At.Equal(*now) || len(old.Stops) != 3 || old.Stops[0].Cause != "lid" {
		t.Fatal(len(s.Stops), old.Stops)
	}
	// ctl reads this within 10 s: keep it small.
	d.sampleOnce(samplerFunc(func() (report.Stats, error) {
		return report.Stats{CPUHistory: make([]float64, 20), MemoryHistory: make([]float64, 20)}, nil
	}))
	s, _ = d.Status()
	if b, _ := json.Marshal(s); len(b) > 8<<10 {
		t.Fatal(len(b))
	}
}

func TestOldStateFileLoads(t *testing.T) {
	d, f, now := setup(t)
	os.MkdirAll(filepath.Dir(d.StatePath), 0o755)
	until := now.Add(time.Minute).UTC().Format(time.RFC3339)
	if err := os.WriteFile(d.StatePath, []byte(`{"maintenance_until":"`+until+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.Load(); err != nil {
		t.Fatal(err)
	}
	f.r = sensors.Reading{}
	d.Tick()
	if s, _ := d.Status(); s.Mode != "maintenance" || len(s.Stops) != 0 {
		t.Fatal(s)
	}
}

// Writing the state comes after everything that protects the owner: a slow
// disk must delay neither the kill nor giving sleep back.
type saveOrder struct {
	fake
	path, before string
	t            *testing.T
}

func (s *saveOrder) unsaved(what string) {
	if b, _ := os.ReadFile(s.path); string(b) != s.before {
		s.t.Error("saved before", what, string(b))
	}
}
func (s *saveOrder) KillJobs() (int, error) { s.unsaved("killing"); return s.fake.KillJobs() }
func (s *saveOrder) SetSleepDisabled(on bool) error {
	s.unsaved("giving sleep back")
	return s.fake.SetSleepDisabled(on)
}
func (s *saveOrder) SleepNow() error { s.unsaved("sleeping"); return s.fake.SleepNow() }

func TestSavingComesLast(t *testing.T) {
	d, _, now := setup(t)
	sys := &saveOrder{path: d.StatePath, t: t}
	d.Sys = sys
	// each runs one change that saves, from a lid closed Mac on its charger.
	each := func(what string, change func()) {
		t.Helper()
		sys.r = sensors.Reading{LidClosed: true, OnAC: true, SleepDisabled: true}
		d.Tick()
		b, _ := os.ReadFile(d.StatePath)
		sys.before, sys.calls = string(b), nil
		change()
		sys.expect(t, "kill", "sleep on", "sleep now")
		if b, _ := os.ReadFile(d.StatePath); string(b) == sys.before {
			t.Error(what, "was not saved")
		}
		sys.before = ""
		os.Remove(d.StatePath)
	}
	unplug := func() {
		*now = now.Add(time.Minute)
		sys.r.OnAC = false
	}
	each("a stop", func() { unplug(); d.Tick() })
	each("on", func() {
		unplug()
		if _, err := d.On(); err != nil {
			t.Fatal(err)
		}
	})
	// Maintenance running out is saved too.
	sys.r = sensors.Reading{LidClosed: true, OnAC: true, SleepDisabled: true}
	d.Off()
	b, _ := os.ReadFile(d.StatePath)
	sys.before, sys.calls = string(b), nil
	*now = now.Add(2 * time.Hour)
	sys.r.OnAC = false
	d.Tick()
	sys.expect(t, "kill", "sleep on", "sleep now")
	if b, _ := os.ReadFile(d.StatePath); strings.Contains(string(b), "maintenance_until") {
		t.Error("the end of maintenance was not saved", string(b))
	}
}
