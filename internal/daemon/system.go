package daemon

import (
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"

	"tentacles/internal/procs"
	"tentacles/internal/sensors"
)

// Mac is the real System.
type Mac struct {
	UID  int
	Self string // path of the tentacles binary
}

func (Mac) Read() (sensors.Reading, error) { return sensors.Read() }

func (Mac) SetSleepDisabled(on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	return pmset("-a", "disablesleep", v)
}

func (Mac) SleepNow() error { return pmset("sleepnow") }

func (m Mac) KillJobs() (int, error) { return procs.KillAll(m.UID, m.Self) }

func pmset(args ...string) error {
	out, err := exec.Command("/usr/bin/pmset", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pmset %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// DryRun reads the real sensors but only logs what it would do.
type DryRun struct {
	Mac
	last string
}

func (d *DryRun) say(format string, a ...any) {
	if s := fmt.Sprintf(format, a...); s != d.last {
		d.last = s
		log.Print("[simulação] " + s)
	}
}

func (d *DryRun) SetSleepDisabled(on bool) error {
	log.Printf("[simulação] disablesleep=%t", on)
	return nil
}

func (d *DryRun) SleepNow() error {
	log.Print("[simulação] sleepnow")
	return nil
}

func (d *DryRun) KillJobs() (int, error) {
	all, err := procs.List(d.UID)
	if err != nil {
		return 0, err
	}
	var names []string
	for _, p := range procs.Victims(all, d.Self, time.Now()) {
		names = append(names, fmt.Sprintf("\n  %d %s", p.PID, p.Path))
	}
	d.say("mataria %d de %d processos:%s", len(names), len(all), strings.Join(names, ""))
	return 0, nil
}
