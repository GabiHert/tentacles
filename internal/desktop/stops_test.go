package desktop

import (
	"testing"
	"time"
)

// news is what is said when a Mac goes from one list of jobs to another.
func news(oldMode string, old []Job, mode string, now []Job) []Notification {
	state := func(mode string, jobs []Job) State {
		return State{App: App{Settings: Settings{Notify: true}},
			Macs: []Mac{{Alias: "office", Mode: mode, answered: true, Jobs: jobs}}}
	}
	return Notifications(state(oldMode, old), state(mode, now), time.Time{})
}

func stoppedJob(name, command, cause string, ran time.Duration) Job {
	start := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	end := start.Add(ran)
	return Job{Name: name, Command: command, State: "interrupted", Cause: cause, Started: start, Ended: &end}
}

func ran(j Job) Job { j.State, j.Ended, j.Cause = "running", nil, ""; return j }

func TestOneStopIsOneNotification(t *testing.T) {
	a := stoppedJob("a", "npm test", "lid", 12*time.Minute)
	b := stoppedJob("b", "make", "lid", 12*time.Minute+time.Second)
	c := stoppedJob("c", "go vet", "lid", 12*time.Minute)
	one := news("working", []Job{ran(a)}, "stopped", []Job{a})
	if len(one) != 1 || one[0].Title != "office stopped, and so did your job" || one[0].Body != "Its lid was opened after 12 min of npm test" {
		t.Fatalf("%+v", one)
	}
	for cause, body := range map[string]string{
		"lid": "Its lid was opened and 3 jobs stopped", "charger": "Its charger was unplugged and 3 jobs stopped",
		"": "It stopped with 3 jobs running",
	} {
		x, y, z := a, b, c
		x.Cause, y.Cause, z.Cause = cause, cause, cause
		got := news("working", []Job{ran(x), ran(y), ran(z)}, "stopped", []Job{x, y, z})
		if len(got) != 1 || got[0].Title != one[0].Title || got[0].Body != body || got[0].Button != "Details" {
			t.Errorf("%q: %+v", cause, got)
		}
	}
	// One of them written down a poll later is the same stop, already told.
	if got := news("stopped", []Job{a, ran(b)}, "stopped", []Job{a, b}); len(got) != 0 {
		t.Errorf("told twice: %+v", got)
	}
	// A later stop is another one.
	later := stoppedJob("d", "make", "lid", time.Hour)
	if got := news("working", []Job{ran(later), a}, "stopped", []Job{later, a}); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestRunAgainIsAboutTheNewestInterruptedJob(t *testing.T) {
	waits := Job{Name: "w", Command: "make", State: "waiting"}
	cut := stoppedJob("a", "npm test", "lid", time.Minute)
	jobs := []Job{waits, cut}
	got := news("stopped", jobs, "working", jobs)
	if len(got) != 1 || got[0].Title != "office is working again" || got[0].Body != "You can run npm test once more" {
		t.Fatalf("%+v", got)
	}
}
