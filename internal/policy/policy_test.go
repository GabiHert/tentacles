package policy

import (
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	active, expired := now.Add(time.Minute), now
	for _, c := range []struct {
		name        string
		closed, ac  bool
		maintenance time.Time
		want        Decision
	}{
		{"closed on charger", true, true, time.Time{}, Decision{Working, true, false}},
		{"open on charger", false, true, time.Time{}, Decision{Stopped, true, true}},
		{"closed on battery", true, false, time.Time{}, Decision{Stopped, false, true}},
		{"open on battery", false, false, time.Time{}, Decision{Stopped, false, true}},
		{"maintenance open on charger", false, true, active, Decision{Maintenance, true, false}},
		{"maintenance on battery sleeps normally", true, false, active, Decision{Maintenance, false, false}},
		{"expired maintenance kills", false, true, expired, Decision{Stopped, true, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Decide(Input{LidClosed: c.closed, OnAC: c.ac, Now: now, MaintenanceUntil: c.maintenance})
			if got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// Another Mac at the end of a cable gives a little power from its own battery.
// It is no charger: the jobs would drain both, after the owner took the
// charger away.
func TestPowerFromAnotherMacIsNoCharger(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		name string
		in   Input
		want Decision
	}{
		{"closed", Input{LidClosed: true, OnAC: true, FromMac: true, Now: now}, Decision{Mode: Stopped, Kill: true}},
		{"open", Input{OnAC: true, FromMac: true, Now: now}, Decision{Mode: Stopped, Kill: true}},
		{"maintenance", Input{LidClosed: true, OnAC: true, FromMac: true, Now: now, MaintenanceUntil: now.Add(time.Minute)}, Decision{Mode: Maintenance}},
		{"on battery", Input{LidClosed: true, FromMac: true, Now: now}, Decision{Mode: Stopped, Kill: true}},
	} {
		if got := Decide(c.in); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestClampMaintenance(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if got := ClampMaintenance(now.Add(5*time.Hour), now); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("got %v", got)
	}
	if got := ClampMaintenance(now.Add(time.Minute), now); !got.Equal(now.Add(time.Minute)) {
		t.Fatalf("got %v", got)
	}
}
