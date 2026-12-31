package desktop

// The loop that looks around once a second: the list of Macs, this Mac, and
// which Macs are due to be asked.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"tentacles/internal/extensions"
	"tentacles/internal/macs"
	"tentacles/internal/remote"
	"tentacles/internal/report"
)

const (
	visibleEvery = 5 * time.Second
	hiddenEvery  = 30 * time.Second
	reportLimit  = 12 * time.Second
)

// machine is one Mac on the list. Its fields are guarded by Service.mu.
type machine struct {
	alias  string
	host   remote.Host
	ctx    context.Context // ends when the Mac leaves the list
	cancel context.CancelFunc
	conn   chan struct{} // held by the poll or the short command talking to it

	last      Mac // what it said
	installed []string
	stopped   []string // of those, the ones whose software is not running

	// gen changes when an action changes the Mac: a report asked for before
	// that is out of date.
	gen     int
	polling bool
	again   bool // ask once more when this poll ends
	asked   time.Time
	waiters []chan struct{} // closed by the next report that counts

	job          string // the long action under way: update, install, start, clean or signin
	pulls        int
	updating     bool // the password was taken and the update is under way
	updateFailed bool
	cancelling   map[string]bool
	checks       map[string]string // by extension: ok, fails, checking or installing
	logs         map[string]string
}

func (s *Service) watch() {
	defer s.wg.Done()
	t := time.NewTicker(s.d.Tick)
	defer t.Stop()
	for {
		visible, ok := s.askVisible()
		if !ok {
			return
		}
		s.mu.Lock()
		s.visible = visible
		every := hiddenEvery
		if visible {
			every, s.opened = visibleEvery, s.d.Now()
		}
		s.pollDue(every)
		s.expire()
		s.checkDue()
		s.publish()
		s.mu.Unlock()
		s.saveSeen()
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		s.reload()
		s.look()
	}
}

// askVisible asks without holding anything: the app answers on its main
// thread, which may be inside Shown or Close right then. ok is false when the
// service closed first; the question is then left behind to be answered.
func (s *Service) askVisible() (visible, ok bool) {
	answer := make(chan bool, 1)
	go func() { answer <- s.d.Visible() }()
	select {
	case v := <-answer:
		return v, true
	case <-s.ctx.Done():
		return false, false
	}
}

// reload reads the list, which the tentacles command changes too.
func (s *Service) reload() {
	s.files.Lock()
	defer s.files.Unlock()
	path, err := macs.DefaultPath()
	if err != nil {
		return
	}
	l, err := macs.Load(path)
	if err != nil {
		return // keep what is known until the file can be read
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apply(l)
}

// apply makes the Macs those of the list. mu is held.
func (s *Service) apply(l *macs.List) {
	s.primary = l.Default
	for alias, m := range s.macs {
		if l.Macs[alias] != m.host {
			m.cancel()
			delete(s.macs, alias)
		}
	}
	for alias, host := range l.Macs {
		if s.macs[alias] != nil {
			continue
		}
		ctx, cancel := context.WithCancel(s.ctx)
		user, address, _ := strings.Cut(string(host), "@")
		s.macs[alias] = &machine{alias: alias, host: host, ctx: ctx, cancel: cancel, conn: make(chan struct{}, 1),
			last:       Mac{User: user, Address: address, Mode: "checking", VersionState: "unknown", Jobs: []Job{}},
			cancelling: map[string]bool{}, checks: map[string]string{}, logs: map[string]string{}}
		if at, ok := s.seen[string(host)]; ok {
			s.macs[alias].last.LastSeen = &at
		}
	}
	// A Mac taken off the list is forgotten.
	listed := map[string]bool{}
	for _, host := range l.Macs {
		listed[string(host)] = true
	}
	for host := range s.seen {
		if !listed[host] {
			delete(s.seen, host)
			s.unsaved = true
		}
	}
}

// look asks this Mac what only it knows.
func (s *Service) look() {
	offline, blocked, useless := s.d.Offline(), s.d.NotificationsBlocked(), s.d.UselessCable()
	login := s.loginAllowed() && s.d.LoginItem()
	claude := s.claudeState()
	var catalog []extensions.Extension
	if dir, err := extensions.Dir(); err == nil {
		catalog, _ = extensions.List(dir) // a broken file of the user's is left out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.offline, s.notifyBlocked, s.loginItem, s.claude, s.uselessCable = offline, blocked, login, claude, useless
	if catalog != nil {
		s.catalog = catalog
	}
	s.followUpdate()
}

func (s *Service) claudeState() Claude {
	c := Claude{Desktop: "missing", Code: "missing", Config: s.d.ClaudeConfig}
	if s.d.Claude != nil {
		c.Desktop, c.Code = s.d.Claude.State(), s.d.Claude.CodeState()
	}
	return c
}

// pollDue asks every Mac that was not asked for this long. mu is held.
func (s *Service) pollDue(every time.Duration) {
	now := s.d.Now()
	for _, m := range s.macs {
		if !m.polling && now.Sub(m.asked) >= every {
			s.startPoll(m)
		}
	}
}

// requestPoll returns a channel that closes once a report asked for from now
// on was applied. mu is held.
func (s *Service) requestPoll(m *machine) <-chan struct{} {
	done := make(chan struct{})
	m.waiters = append(m.waiters, done)
	if m.polling {
		m.again = true
	} else {
		s.startPoll(m)
	}
	return done
}

// startPoll starts the only goroutine that asks this Mac. mu is held.
func (s *Service) startPoll(m *machine) {
	if s.closed {
		return
	}
	m.polling, m.asked = true, s.d.Now()
	s.spawn(func() { s.poll(m) })
}

// hold takes the Mac's connection, unless ctx or the Mac ends first.
func (m *machine) hold(ctx context.Context) (release func(), err error) {
	select {
	case m.conn <- struct{}{}:
		return func() { <-m.conn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.ctx.Done():
		return nil, m.ctx.Err()
	}
}

func (s *Service) client(m *machine) remote.Client {
	return remote.Client{Host: m.host, Binary: s.d.Binary}
}

func (s *Service) poll(m *machine) {
	for {
		release, err := m.hold(m.ctx)
		if err != nil { // removed, or closing
			s.mu.Lock()
			closeAll(m.waiters)
			m.waiters, m.polling = nil, false
			s.mu.Unlock()
			return
		}
		s.mu.Lock()
		gen, waiters := m.gen, m.waiters
		m.waiters, m.again = nil, false
		s.mu.Unlock()

		ctx, cancel := context.WithTimeout(m.ctx, reportLimit)
		c, by := s.client(m), remote.Connection("")
		c.Connected = func(way remote.Connection) { by = way }
		r, err := c.Report(ctx)
		cancel()
		release()
		projects, _ := remote.Projects()

		s.mu.Lock()
		if m.ctx.Err() != nil { // removed, or closing
			closeAll(append(waiters, m.waiters...))
			m.waiters, m.polling = nil, false
			s.mu.Unlock()
			return
		}
		if m.gen != gen {
			m.waiters = append(waiters, m.waiters...)
			s.mu.Unlock()
			continue
		}
		s.heard(m, r, projects, err)
		if !errors.Is(err, context.Canceled) {
			m.last.Connection = string(by)
		}
		s.publish()
		closeAll(waiters)
		again := m.again
		if !again {
			m.polling = false
		}
		s.mu.Unlock()
		if !again {
			return
		}
	}
}

func closeAll(all []chan struct{}) {
	for _, c := range all {
		close(c)
	}
}

// heard records what a poll found. mu is held.
func (s *Service) heard(m *machine, r *report.Report, projects map[string]string, err error) {
	if errors.Is(err, context.Canceled) {
		return // given up on, which says nothing about the Mac
	}
	last := &m.last
	last.Stats = nil
	switch {
	case errors.Is(err, remote.ErrNoAnswer), errors.Is(err, context.DeadlineExceeded):
		last.Mode = "noanswer"
		if errors.Is(err, remote.ErrKeyChanged) {
			last.Mode = "keychanged"
		}
	case errors.Is(err, remote.ErrKeyChanged):
		last.Mode = "keychanged"
	case errors.Is(err, remote.ErrTooOld):
		last.Mode, last.Version, last.VersionState = "outdated", "", "old"
	case err != nil:
		// It answers over SSH, but not as a Mac with a guard does.
		last.Mode = "unprotected"
		s.d.Log("%s: %v", m.alias, err)
	default:
		now := s.d.Now()
		last.LastSeen, last.answered = &now, true
		s.seen[string(m.host)], s.unsaved = now, true
		last.Version = strings.TrimPrefix(r.Version, "v")
		last.VersionState = versionState(s.d.Version, r.Version)
		if last.VersionState != "old" {
			m.updateFailed = false
		}
		last.ClaudeInstalled, last.ClaudeSignedIn = r.Claude.Installed, r.Claude.SignedIn
		// What could not tell this time is as it was last known.
		stopped := slices.Clone(r.Stopped)
		for _, name := range r.Unsure {
			if slices.Contains(m.stopped, name) {
				stopped = append(stopped, name)
			}
		}
		for _, name := range stopped {
			// It ran until now, so a check that failed before says nothing.
			if !slices.Contains(m.stopped, name) && m.checks[name] == "fails" {
				delete(m.checks, name)
			}
		}
		m.installed, m.stopped = r.Extensions, stopped
		last.Jobs = jobsOf(r.Jobs, projects)
		last.Mode, last.MaintenanceUntil = "unprotected", nil
		if st := r.Status; st != nil {
			last.Mode, last.LidClosed, last.OnCharger = string(st.Mode), st.LidClosed, st.OnAC
			if !st.MaintenanceUntil.IsZero() {
				until := st.MaintenanceUntil
				last.MaintenanceUntil = &until
			}
			last.Stats = statsOf(st.Stats)
		}
		if takesJobs(last.Mode) { // what runs may be news again when it stops
			for _, name := range r.Extensions {
				if !slices.Contains(r.Stopped, name) && !slices.Contains(r.Unsure, name) {
					delete(s.sent, stoppedID(m.alias, name))
				}
			}
		}
		for name := range m.cancelling {
			if !slices.ContainsFunc(last.Jobs, func(j Job) bool { return j.Name == name && pending(j.State) }) {
				delete(m.cancelling, name)
			}
		}
	}
}
