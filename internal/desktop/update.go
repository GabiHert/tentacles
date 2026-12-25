package desktop

// The app's own updates: what the screens show, when to look and when to
// install without being asked.

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	checkEvery = 6 * time.Hour
	updateWait = 24 * time.Hour // for the app to have nothing under way
)

var errUpdating = fail("busy", "The app is about to restart to update. Try again in a moment.")

// updates is guarded by Service.mu.
type updates struct {
	status    UpdateStatus
	installed bool // the app was just updated
	checking  bool // a person asked for a check
	looking   bool // a check is under way
	failed    bool // the check a person asked for found no network
	looked    time.Time
	checkedAt *time.Time
	handed    bool   // to the installer: the app quits now
	tried     string // the release an install was started for, in this run
	undone    string // the release an earlier run handed over
}

func (u updates) view() Update {
	v := Update{State: "current", Latest: u.status.Latest, CheckedAt: u.checkedAt}
	switch {
	case u.checking:
		v.State = "checking"
	case u.status.State == "downloading" || u.status.State == "verifying" || u.status.State == "installing":
		v.State = "downloading"
	case u.status.State == "failed":
		v.State, v.Error = "failed", u.status.Error
	case u.failed:
		v.State, v.Error = "failed", "network"
	case u.status.Newer && u.undone != "" && u.undone == u.status.Latest:
		// It was installed and is still newer than this one: it did not start,
		// and the installer put this version back.
		v.State, v.Error = "failed", "other"
	case u.status.Newer:
		v.State = "new"
	case u.installed:
		v.State = "updated"
	}
	return v
}

func (s *Service) followUpdate() {
	if s.d.Updater != nil {
		s.update.status = s.d.Updater.Status()
	}
	if s.update.status.State == "failed" {
		s.update.handed = false // the installer did not start
	}
}

// checkDue looks for a release now and then, and installs it when nobody
// would be interrupted. mu is held.
func (s *Service) checkDue() {
	u := &s.update
	if s.d.Updater == nil {
		return
	}
	if now := s.d.Now(); !u.looking && now.Sub(u.looked) >= checkEvery {
		u.looking, u.looked = true, now
		s.spawn(func() { s.lookForUpdate(s.ctx, false) })
	}
	latest := u.status.Latest
	if s.cfg.AutoUpdate && u.view().State == "new" && u.tried != latest && s.cfg.Tried != latest &&
		!s.visible && s.acting == 0 && !s.setupUnderWay() {
		u.tried = latest
		s.spawn(func() {
			err := s.d.Updater.Start(func(release string) error { return s.handOver(false, release) })
			if err != nil {
				s.d.Log("update: %v", err)
			}
		})
	}
}

// setupUnderWay reports whether quitting would cut a setup off. mu is held.
func (s *Service) setupUnderWay() bool {
	return s.setup != nil && (s.setup.busy || s.setup.password != nil)
}

// handOver returns once replacing the app would interrupt nothing: no action
// and no setup, and for an update nobody asked for, no window or popover. From
// then on nothing is installed on a Mac. The release is noted first: only one
// handed over can be rolled back, and it must not be tried again by itself
// after that. The updater calls it.
func (s *Service) handOver(asked bool, release string) error {
	until := s.d.Now().Add(updateWait).Round(0) // the clock, which runs in sleep
	t := time.NewTicker(s.d.Tick)
	defer t.Stop()
	for {
		visible := false
		if !asked {
			v, ok := s.askVisible()
			if !ok {
				return s.ctx.Err()
			}
			visible = v
		}
		if s.d.Now().After(until) {
			return errors.New("The app stayed in use for a day, so the update was left for later")
		}
		s.mu.Lock()
		if !s.closed && !visible && s.acting == 0 && !s.setupUnderWay() {
			s.update.handed = true
			s.mu.Unlock()
			return s.note(release)
		}
		s.mu.Unlock()
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-t.C:
		}
	}
}

// lookForUpdate asks for the newest release. Only a check a person asked for
// shows that it failed.
func (s *Service) lookForUpdate(ctx context.Context, asked bool) {
	st, err := s.d.Updater.Check(ctx)
	if err != nil {
		st = s.d.Updater.Status()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := &s.update
	u.looking = false
	if asked {
		u.checking, u.failed = false, err != nil
	}
	if err == nil {
		now := s.d.Now()
		u.status, u.checkedAt, u.failed = st, &now, false
	} else {
		u.status = st
		s.d.Log("update check: %v", err)
	}
	s.publish()
}

// note saves the release about to be installed. Without that it is not
// installed.
func (s *Service) note(release string) error {
	s.files.Lock()
	defer s.files.Unlock()
	s.mu.Lock()
	cfg := s.cfg
	cfg.Tried = release
	s.mu.Unlock()
	err := cfg.save()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.update.handed = false
		return fmt.Errorf("The update was not installed, since it could not be noted: %w", err)
	}
	s.cfg.Tried = release
	return nil
}
