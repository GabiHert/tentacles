package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tentacles/internal/ctl"
	"tentacles/internal/daemon"
	"tentacles/internal/sensors"
)

// lid is a System that only reads: nothing is ever done to this Mac.
type lid struct{ closed bool }

func (l *lid) Read() (sensors.Reading, error) {
	return sensors.Reading{LidClosed: l.closed, OnAC: true, SleepDisabled: true}, nil
}
func (l *lid) SetSleepDisabled(bool) error { return nil }
func (l *lid) SleepNow() error             { return nil }
func (l *lid) KillJobs() (int, error)      { return 0, nil }

func TestOnIfClosedExitsWithItsOwnCode(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "tentacles") // socket paths have a short limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	old := daemonSocket
	daemonSocket = filepath.Join(dir, "s")
	defer func() { daemonSocket = old }()
	l, err := ctl.Listen(daemonSocket, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	sys := &lid{}
	go ctl.Serve(l, &daemon.Daemon{Sys: sys, StatePath: filepath.Join(dir, "state.json"), Now: time.Now})

	err = run([]string{"on", "--if-closed"})
	if !errors.Is(err, ctl.ErrLidOpen) || exitCode(err) != 3 {
		t.Fatal(err, exitCode(err))
	}
	sys.closed = true
	capture(t, func() { err = run([]string{"on", "--if-closed"}) })
	if err != nil {
		t.Fatal(err)
	}
	// Only the daemon of this Mac is asked, never one over SSH.
	for _, args := range [][]string{{"-m", "office", "on", "--if-closed"}, {"off", "--if-closed"}} {
		if err := run(args); err == nil {
			t.Error("accepted", args)
		}
	}
	if exitCode(errors.New("x")) != 1 {
		t.Error("other failures")
	}
}
