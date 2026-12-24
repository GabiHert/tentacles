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
		{"fechada na tomada", true, true, time.Time{}, Decision{Working, true, false}},
		{"aberta na tomada", false, true, time.Time{}, Decision{Stopped, true, true}},
		{"fechada na bateria", true, false, time.Time{}, Decision{Stopped, false, true}},
		{"aberta na bateria", false, false, time.Time{}, Decision{Stopped, false, true}},
		{"manutenção aberta na tomada", false, true, active, Decision{Maintenance, true, false}},
		{"manutenção na bateria dorme normal", true, false, active, Decision{Maintenance, false, false}},
		{"manutenção vencida mata", false, true, expired, Decision{Stopped, true, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Decide(Input{c.closed, c.ac, now, c.maintenance})
			if got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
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
