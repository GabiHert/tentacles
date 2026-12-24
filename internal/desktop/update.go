package desktop

// The app's own updates: what the screens show, when to look and when to
// install without being asked.

import (
	"context"
	"time"
)

const checkEvery = 6 * time.Hour

// updates is guarded by Service.mu.
type updates struct {
	status    UpdateStatus
	installed bool // the app was just updated
	checking  bool // a person asked for a check
	looking   bool // a check is under way
	failed    bool // the check a person asked for found no network
	looked    time.Time
	checkedAt *time.Time
	tried     string // the release already installed by itself, or tried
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
	if s.cfg.AutoUpdate && u.view().State == "new" && u.tried != u.status.Latest &&
		!s.d.Visible() && s.acting == 0 && s.setup == nil {
		u.tried = u.status.Latest
		s.spawn(func() {
			if err := s.d.Updater.Start(); err != nil {
				s.d.Log("update: %v", err)
			}
		})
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
