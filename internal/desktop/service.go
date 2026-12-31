package desktop

// The service holds what is known. Everything that changes it takes mu, then
// calls publish, which numbers the new state and says what follows from it.

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"tentacles/internal/extensions"
	"tentacles/internal/remote"
)

// Service is the app without its windows.
type Service struct {
	d      Deps
	ctx    context.Context // ends with Close, and every ssh with it
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// files is held from reading a file to applying it, and while writing one.
	files sync.Mutex

	mu      sync.Mutex
	closed  bool
	changed chan struct{} // closed, then replaced, by each new revision
	state   State
	macs    map[string]*machine
	primary string // the default Mac
	cfg     config
	seen    map[string]time.Time // when each address last answered
	unsaved bool                 // seen changed since it was written
	savedAt time.Time
	catalog []extensions.Extension

	offline       bool
	uselessCable  bool
	notifyBlocked bool
	loginItem     bool
	claude        Claude
	testing       bool // the MCP server
	update        updates
	show          Show
	setup         *setupRun

	visible bool      // as last asked
	acting  int       // actions under way
	opened  time.Time // when the popover or the window was last on screen
	started time.Time
	sent    map[string]bool // notifications, by ID
	icon    Icon
	effects []func() // for the goroutine that talks to macOS
	kick    chan struct{}
}

// New reads what is known and starts watching the Macs.
func New(d Deps) *Service {
	d.fill()
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{d: d, ctx: ctx, cancel: cancel, changed: make(chan struct{}), macs: map[string]*machine{},
		sent: map[string]bool{}, kick: make(chan struct{}, 1), show: Show{View: "mac"}}
	s.started = d.Now()
	s.opened = s.started
	s.loadSettings()
	s.loadSeen()
	s.reload()
	s.look()
	s.mu.Lock()
	s.publish()
	s.wg.Add(2)
	s.mu.Unlock()
	go s.watch()
	go s.perform()
	return s
}

// Close stops every goroutine and ssh, and releases who waits for the state.
func (s *Service) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.stopSetup()
		s.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// spawn runs f unless the service is closing. mu is held.
func (s *Service) spawn(f func()) {
	if s.closed {
		return
	}
	s.wg.Go(f)
}

// State is what there is to show now.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	st.Now = s.d.Now()
	return st
}

// next returns the state once its revision is not since, or when the wait, the
// request or the service ends.
func (s *Service) next(ctx context.Context, since int64) State {
	timer := time.NewTimer(s.d.Wait)
	defer timer.Stop()
	for {
		s.mu.Lock()
		rev, changed := s.state.Rev, s.changed
		s.mu.Unlock()
		if rev != since {
			break
		}
		select {
		case <-changed:
			continue
		case <-timer.C:
		case <-ctx.Done():
		case <-s.ctx.Done():
		}
		break
	}
	return s.State()
}

// Shown is for the app to call when the popover or the window opens, so that
// what happened is seen and the Macs are asked at once.
func (s *Service) Shown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened = s.d.Now()
	s.pollDue(5 * time.Second)
	s.publish()
}

// publish makes a new revision if anything changed, and queues what follows
// from the change. mu is held.
func (s *Service) publish() {
	old := s.state
	next := s.build()
	next.Rev, next.Now = old.Rev, old.Now
	now := s.d.Now()
	// The minute is part of what is shown: "14 min" becomes "15 min".
	if !reflect.DeepEqual(old, next) || !now.Truncate(time.Minute).Equal(old.Now.Truncate(time.Minute)) {
		next.Rev, next.Now = old.Rev+1, now
		s.state = next
		close(s.changed)
		s.changed = make(chan struct{})
		if old.Rev > 0 {
			s.announce(old, next)
		}
	}
	if icon := IconFor(s.state, s.opened); icon != s.icon {
		s.icon = icon
		s.effect(func() { s.d.SetIcon(icon) })
	}
}

// announce sends each notification once.
func (s *Service) announce(old, next State) {
	for _, m := range next.Macs {
		if live(m.Mode) {
			delete(s.sent, m.Alias+"/unprotected") // the guard may fail again
		}
	}
	for _, n := range Notifications(old, next, s.started) {
		if !s.sent[n.ID] {
			s.sent[n.ID] = true
			s.effect(func() { s.d.Notify(n) })
		}
	}
}

// effect queues a call to macOS: none is made with mu held.
func (s *Service) effect(f func()) {
	s.effects = append(s.effects, f)
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) perform() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.kick:
		}
		s.mu.Lock()
		all := s.effects
		s.effects = nil
		s.mu.Unlock()
		for _, f := range all {
			if s.ctx.Err() == nil {
				f()
			}
		}
	}
}

// build copies what is known into a State that nothing changes afterwards.
func (s *Service) build() State {
	st := State{
		Offline: s.offline, UselessCable: s.uselessCable,
		App: App{Version: s.d.Version, Update: s.update.view(), Settings: Settings{
			AutoUpdate: s.cfg.AutoUpdate, OpenAtLogin: s.cfg.OpenAtLogin, Notify: s.cfg.Notify, NotifyBlocked: s.notifyBlocked,
		}},
		Macs:   []Mac{},
		Claude: s.claude,
		Show:   s.show,
	}
	if s.loginAllowed() {
		st.App.Settings.OpenAtLogin = s.loginItem
	}
	if s.testing {
		st.Claude.Desktop = "testing"
	}
	for _, m := range s.macs {
		v := s.view(m)
		if v.Connection == string(remote.Cable) { // it needs no other network, and works
			st.Offline, st.UselessCable = false, false
		}
		st.Macs = append(st.Macs, v)
	}
	slices.SortFunc(st.Macs, func(a, b Mac) int { return strings.Compare(a.Alias, b.Alias) })
	if s.setup != nil && s.setup.view != nil {
		v := *s.setup.view
		v.Items = slices.Clone(v.Items)
		st.Setup = &v
	}
	return st
}
