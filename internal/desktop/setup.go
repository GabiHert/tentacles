package desktop

// Adding a Mac: find it, show its key, let this Mac in, install the guard and
// then the software. The password stays in memory until that ends, is stopped
// or 15 minutes pass.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"tentacles/internal/macs"
	"tentacles/internal/remote"
)

// setupRun is one attempt. Its fields are guarded by Service.mu; one that is
// no longer Service.setup was stopped, and what it finds counts for nothing.
type setupRun struct {
	view     *Setup // nil until the Mac answered
	key      remote.Key
	host     remote.Host
	ctx      context.Context
	cancel   context.CancelFunc
	busy     bool
	password secret
	// deadline is when the password is forgotten, by the clock: a timer
	// stands still while the Mac sleeps.
	deadline time.Time
	missed   bool // this step needed a password that was no longer held
}

var basics = []string{"key", "access", "guard"}

// keyOnly is what to do on a Mac that takes no password any more.
const keyOnly = "This Mac was prepared before and only lets in keys it knows. On that Mac, delete " +
	"/etc/ssh/sshd_config.d/050-tentacles.conf as an administrator, then try again."

var (
	errStopped = errors.New("stopped")
	// Not "password": nothing was wrong with it, it is just no longer held.
	errRetype = fail("expired", "Type the password again.")
)

// forget zeroes the password. mu is held.
func (r *setupRun) forget() {
	clear(r.password)
	r.password = nil
}

// expire forgets a password that was kept long enough. mu is held.
func (s *Service) expire() {
	if r := s.setup; r != nil && r.password != nil && !s.d.Now().Before(r.deadline) {
		r.forget()
	}
}

// holds reports whether a password is in memory.
func (s *Service) holds() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	return s.setup != nil && s.setup.password != nil
}

// stopSetup forgets the setup. mu is held.
func (s *Service) stopSetup() {
	if r := s.setup; r != nil {
		r.cancel()
		r.forget()
		s.setup = nil
	}
}

func (s *Service) setupStop(none) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopSetup()
	s.publish()
	return nil
}

// checkNames refuses what the list would refuse, before anything is asked.
func checkNames(alias, address string) error {
	probe := func() *macs.List { return &macs.List{Macs: map[string]remote.Host{}} }
	if probe().Add(alias, "a@b") != nil {
		return fail("badname", "Use lowercase letters, digits and dashes.")
	}
	if probe().Add("a", address) != nil {
		return fail("badaddress", "Write it as user@mac.local")
	}
	path, err := macs.DefaultPath()
	if err != nil {
		return err
	}
	l, err := macs.Load(path)
	if err != nil {
		return err
	}
	if _, ok := l.Macs[alias]; ok {
		return fail("taken", "You already have a Mac called "+alias+".")
	}
	return nil
}

func (s *Service) setupConnect(in struct{ Address, Alias string }) error {
	address := strings.TrimSpace(in.Address)
	if err := checkNames(in.Alias, address); err != nil {
		return err
	}
	s.mu.Lock()
	if s.setup != nil && s.setup.busy {
		s.mu.Unlock()
		return fail("busy", "Another Mac is being added.")
	}
	s.stopSetup()
	r := &setupRun{host: remote.Host(address), busy: true}
	r.ctx, r.cancel = context.WithCancel(s.ctx)
	s.setup = r
	s.publish()
	s.mu.Unlock()

	key, err := remote.HostKey(r.ctx, r.host)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setup != r {
		return nil
	}
	r.busy = false
	if err != nil {
		s.stopSetup()
		var e *remote.Error
		switch {
		case errors.Is(err, remote.ErrNoAnswer):
			return fail("unreachable", err.Error())
		case !errors.As(err, &e) && strings.HasPrefix(err.Error(), "invalid address"):
			return fail("badaddress", "Write it as user@mac.local")
		}
		return err
	}
	r.key = key
	user, addr, _ := strings.Cut(address, "@")
	r.view = &Setup{Step: "verify", Alias: in.Alias, User: user, Address: addr, Fingerprint: key.Fingerprint,
		Known: key.State == remote.KeyTrusted, Items: []SetupItem{}}
	if key.State == remote.KeyChanged {
		r.view.Step = "changed"
	}
	s.publish()
	return nil
}

// begin takes the setup for one step that works on the Mac.
func (s *Service) begin(steps ...string) (*setupRun, error) {
	r := s.setup
	switch {
	case s.update.handed:
		return nil, errUpdating
	case r == nil || r.view == nil:
		return nil, fail("failed", "Start again: no Mac is being added.")
	case r.busy:
		return nil, fail("busy", "That is already under way.")
	case r.view.Step == "changed":
		return nil, fail("keychanged", remote.ErrKeyChanged.Error())
	case !slices.Contains(steps, r.view.Step):
		return nil, fail("failed", "That step is over.")
	}
	r.busy, r.missed = true, false
	return r, nil
}

// put changes what the setup shows, unless it was stopped.
func (s *Service) put(r *setupRun, change func(*Setup)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setup != r {
		return errStopped
	}
	change(r.view)
	s.publish()
	return nil
}

func item(v *Setup, id string) *SetupItem {
	i := slices.IndexFunc(v.Items, func(it SetupItem) bool { return it.ID == id })
	return &v.Items[i]
}

// setupClient asks the password of the setup. What it prints goes to log.
func (s *Service) setupClient(r *setupRun, log *logTail) remote.Client {
	return remote.Client{Host: r.host, Binary: s.d.Binary, Out: log, Err: log,
		Password: func() ([]byte, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.expire()
			if len(r.password) == 0 {
				r.missed = true
				return nil, remote.ErrPassword
			}
			return r.password.copy()
		}}
}

// failed marks an item with why. A refused password is forgotten, and asked
// for again where it is typed.
func (s *Service) failed(r *setupRun, id string, err error, log *logTail) {
	e := asError(err)
	if errors.Is(err, remote.ErrKeyOnly) {
		e = fail("failed", keyOnly)
	}
	said := log.String()
	detail := lastLine(said)
	var re *remote.Error
	if errors.As(err, &re) && re.Detail != "" {
		detail = re.Detail
	}
	if detail == "" || errors.Is(err, remote.ErrKeyOnly) {
		detail = e.Message
	}
	code := "other"
	switch {
	case errors.Is(err, remote.ErrNoAnswer):
		code = "connection"
	case strings.Contains(said, "GB are needed"):
		code = "space"
	case strings.Contains(said, "curl: ("):
		code = "download"
	}
	s.put(r, func(v *Setup) {
		it := item(v, id)
		it.State, it.Error, it.Detail = "failed", code, detail
		if errors.Is(err, remote.ErrPassword) {
			r.forget()
			v.Step = "verify"
		}
		if errors.Is(err, remote.ErrKeyChanged) {
			v.Step = "changed"
		}
	})
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSpace(s[strings.LastIndexByte(s, '\n')+1:])
}

// finish ends a step. It returns what to answer: nothing for a stopped one.
func (s *Service) finish(r *setupRun, err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setup != r {
		return nil
	}
	r.busy = false
	if errors.Is(err, remote.ErrKeyOnly) {
		return fail("failed", keyOnly)
	}
	// Refused and no longer held are not the same thing to read.
	if errors.Is(err, remote.ErrPassword) && r.missed {
		return errRetype
	}
	return err
}

func (s *Service) setupPrepare(in struct{ Password secret }) error {
	defer clear(in.Password)
	s.mu.Lock()
	if s.setup == nil && len(in.Password) == 0 { // the app started again meanwhile
		s.mu.Unlock()
		return errRetype
	}
	r, err := s.begin("verify", "preparing")
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if len(in.Password) > 0 {
		r.forget()
		r.password = slices.Clone(in.Password)
		r.deadline = s.d.Now().Add(s.d.PasswordTTL).Round(0)
	}
	s.expire()
	held := r.password != nil
	if !held {
		r.view.Step = "verify" // where it is typed
		s.publish()
	}
	s.mu.Unlock()
	if !held {
		return s.finish(r, errRetype)
	}
	return s.finish(r, s.prepare(r))
}

func (s *Service) prepare(r *setupRun) error {
	if err := remote.Trust(r.key); err != nil {
		if errors.Is(err, remote.ErrKeyChanged) {
			s.put(r, func(v *Setup) { v.Step = "changed" })
		}
		return err
	}
	err := s.put(r, func(v *Setup) {
		v.Step, v.Items = "preparing", nil
		for _, id := range basics {
			v.Items = append(v.Items, SetupItem{ID: id, State: "waiting"})
		}
	})
	if err != nil {
		return err
	}
	log := &logTail{}
	c := s.setupClient(r, log)
	for i, step := range []func(context.Context) error{c.EnsureKey, c.LetIn, c.Prepare} {
		if err := s.put(r, func(v *Setup) { v.Items[i].State = "working" }); err != nil {
			return err
		}
		if err := step(r.ctx); err != nil {
			s.failed(r, basics[i], err, log)
			return err
		}
		if err := s.put(r, func(v *Setup) { v.Items[i].State = "done" }); err != nil {
			return err
		}
	}
	// The Mac is ready: it goes on the list now, so that closing the window
	// does not lose it.
	s.mu.Lock()
	alias := r.view.Alias
	s.mu.Unlock()
	if r.ctx.Err() != nil {
		return errStopped
	}
	err = s.writeList(func(l *macs.List) error {
		if h, ok := l.Macs[alias]; ok && h != r.host {
			return fail("taken", "You already have a Mac called "+alias+".")
		}
		return l.Add(alias, string(r.host))
	})
	if err != nil {
		return err
	}
	s.connectClaudeCode()
	return s.put(r, func(v *Setup) { v.Step = "software" })
}

// connectClaudeCode gives Claude Code its skill, as "tentacles setup" does, so
// that it can send jobs to the Mac just added. The Mac is ready either way.
func (s *Service) connectClaudeCode() {
	if s.d.Claude == nil || s.d.Claude.CodeState() != "off" {
		return
	}
	if err := s.d.Claude.ConnectCode(s.d.Skill); err != nil {
		s.d.Log("connect Claude Code: %v", err)
	}
	s.refreshClaude()
}

func (s *Service) setupInstall(in struct{ Extensions []string }) error {
	s.mu.Lock()
	r, err := s.begin("software", "installing")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.finish(r, s.install(r, in.Extensions))
}

func (s *Service) install(r *setupRun, names []string) error {
	// The disk limit goes first: containers installed after it share it.
	names = slices.Clone(names)
	slices.SortStableFunc(names, func(a, b string) int {
		first := func(n string) int {
			if n == "disk-limit" {
				return 0
			}
			return 1
		}
		return first(a) - first(b)
	})
	var scripts []string
	for _, n := range names {
		e, err := s.script(n)
		if err != nil {
			return err
		}
		scripts = append(scripts, e.Script)
	}
	err := s.put(r, func(v *Setup) {
		v.Step = "installing"
		v.Items = slices.DeleteFunc(v.Items, func(it SetupItem) bool { return !slices.Contains(basics, it.ID) })
		for _, n := range names {
			v.Items = append(v.Items, SetupItem{ID: n, State: "waiting"})
		}
	})
	if err != nil {
		return err
	}
	var first error
	for i, name := range names {
		if err := s.put(r, func(v *Setup) { item(v, name).State = "working" }); err != nil {
			return err
		}
		log := &logTail{}
		if err := s.setupClient(r, log).Extend(r.ctx, name, scripts[i], nil); err != nil {
			s.failed(r, name, err, log)
			if first == nil {
				first = err
			}
			// Without the connection or the password the rest fails too.
			if errors.Is(err, remote.ErrNoAnswer) || errors.Is(err, remote.ErrPassword) || errors.Is(err, remote.ErrNotAdmin) {
				break
			}
			continue
		}
		if err := s.put(r, func(v *Setup) { item(v, name).State = "done" }); err != nil {
			return err
		}
	}
	if first != nil {
		return first
	}
	return s.put(r, func(v *Setup) { v.Step = "done"; r.forget() })
}
