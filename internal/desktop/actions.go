package desktop

// The actions of api.ts. Each answers when it has finished, and what it
// changed shows in the state by then. A window that closes does not stop one:
// only Close does, or taking the Mac off the list.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"tentacles/internal/extensions"
	homedir "tentacles/internal/home"
	"tentacles/internal/macs"
	"tentacles/internal/remote"
)

const (
	outputLines  = 200
	commandLimit = 30 * time.Second // for one short command there
)

func fail(code, message string) *Error { return &Error{Code: code, Message: message} }

var errTooLong = fail("failed", "It took too long on that Mac, so it was given up.")

// within runs f with a time limit.
func within(parent context.Context, limit time.Duration, f func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	if err := f(ctx); err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errTooLong
	} else {
		return err
	}
}

var errBusyMac = fail("busy", "That Mac is busy with something else. Try again when it is done.")

// asError gives a failure its code.
func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	code := "failed"
	for _, k := range []struct {
		err  error
		code string
	}{
		{remote.ErrPassword, "password"}, {remote.ErrNotAdmin, "notadmin"}, {remote.ErrKeyChanged, "keychanged"},
		{remote.ErrNoAnswer, "connection"}, {remote.ErrBusy, "busy"}, {remote.ErrBlocked, "blocked"},
		{remote.ErrMissingPath, "missingpath"}, {remote.ErrBadToken, "badtoken"},
	} {
		if errors.Is(err, k.err) {
			code = k.code
			break
		}
	}
	if said := reason(err); code == "failed" && said != "" {
		return fail(code, said)
	}
	return fail(code, err.Error())
}

// reason is what the tentacles command of the other Mac said, which is written
// for people. The last line of any other program may be noise.
func reason(err error) string {
	var there *remote.Error
	if !errors.As(err, &there) {
		return ""
	}
	said, ours := strings.CutPrefix(there.Detail, "tentacles:")
	said = strings.TrimSpace(said)
	if !ours || said == "" {
		return ""
	}
	// A sentence starts with a capital, but a job's name stays as it is.
	first, _, _ := strings.Cut(said, " ")
	if !strings.ContainsFunc(first, func(r rune) bool { return r < 'a' || r > 'z' }) {
		said = strings.ToUpper(said[:1]) + said[1:]
	}
	return said
}

type action func(*Service, []byte) (any, error)

// on reads an action's input.
func on[In any](f func(*Service, In) (any, error)) action {
	return func(s *Service, body []byte) (any, error) {
		var in In
		if len(body) > 0 {
			if err := json.Unmarshal(body, &in); err != nil {
				return nil, fail("failed", "The request cannot be read.")
			}
		}
		return f(s, in)
	}
}

// done is an action that answers with nothing.
func done[In any](f func(*Service, In) error) action {
	return on(func(s *Service, in In) (any, error) { return nil, f(s, in) })
}

type (
	none    struct{}
	oneMac  struct{ Mac string }
	oneJob  struct{ Mac, Job string }
	secretM struct {
		Mac, Name string
		Password  secret
	}
)

var actions = map[string]action{
	"refresh":                  done((*Service).refresh),
	"pause":                    done(func(s *Service, in oneMac) error { return s.control(in.Mac, "off") }),
	"resume":                   done((*Service).resume),
	"output":                   on((*Service).output),
	"startJob":                 on((*Service).startJob),
	"cancelJob":                done((*Service).cancelJob),
	"pull":                     on((*Service).pull),
	"cleanJobs":                done((*Service).cleanJobs),
	"checkExtensions":          done((*Service).checkExtensions),
	"installExtension":         done((*Service).installExtension),
	"createExtension":          on((*Service).createExtension),
	"updateMac":                done((*Service).updateMac),
	"removeMac":                done((*Service).removeMac),
	"checkUpdate":              done((*Service).checkUpdate),
	"installUpdate":            done((*Service).installUpdate),
	"setSettings":              done((*Service).setSettings),
	"openNotificationSettings": done((*Service).openNotificationSettings),
	"connectDesktop":           done(claudeDoes(ClaudeApps.Connect)),
	"disconnectDesktop":        done(claudeDoes(ClaudeApps.Disconnect)),
	"restartDesktop":           done(claudeDoes(ClaudeApps.Restart)),
	"testDesktop":              on((*Service).testDesktop),
	"showDesktopConfig":        done((*Service).showDesktopConfig),
	"connectCode":              done((*Service).connectCode),
	"disconnectCode":           done(claudeDoes(ClaudeApps.DisconnectCode)),
	"lookForClaude":            done((*Service).lookForClaude),
	"signIn":                   done((*Service).signIn),
	"setupConnect":             done((*Service).setupConnect),
	"setupStop":                done((*Service).setupStop),
	"setupPrepare":             done((*Service).setupPrepare),
	"setupInstall":             done((*Service).setupInstall),
	"setupFinish":              done((*Service).setupStop),
	"openWindow":               done((*Service).openWindow),
	"closePopover":             done(func(s *Service, _ none) error { s.d.HidePopover(); return nil }),
	"popoverHeight":            done((*Service).popoverHeight),
	"copy":                     done(func(s *Service, in struct{ Text string }) error { s.d.CopyText(in.Text); return nil }),
}

// quiet actions do nothing that an update of the app would interrupt.
var quiet = map[string]bool{"output": true, "popoverHeight": true, "closePopover": true}

// act runs one action. Close waits for it.
func (s *Service) act(name string, body []byte) (any, error) {
	f := actions[name]
	if f == nil {
		return nil, fail("failed", "There is no action "+name+".")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, fail("failed", "The app is closing.")
	}
	s.wg.Add(1)
	if !quiet[name] {
		s.acting++
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if !quiet[name] {
			s.acting--
		}
		s.mu.Unlock()
		s.wg.Done()
	}()
	out, err := f(s, body)
	if err != nil {
		e := asError(err)
		s.d.Log("%s: %s: %s", name, e.Code, e.Message) // never the input
		return nil, e
	}
	return out, nil
}

func (s *Service) machine(alias string) (*machine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.macs[alias]; m != nil {
		return m, nil
	}
	return nil, fail("failed", "There is no Mac called "+alias+".")
}

// short runs one quick command there, taking turns with the polls.
func (s *Service) short(m *machine, f func(context.Context) error) error {
	release, err := m.hold(m.ctx)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(m.ctx, commandLimit)
	defer cancel()
	return f(ctx)
}

// changed marks what was asked before as out of date. mu is held.
func (s *Service) changedMac(m *machine) {
	m.gen++
	s.publish()
}

// after waits for a report asked for after an action.
func (s *Service) after(m *machine) {
	s.mu.Lock()
	m.gen++
	var reported <-chan struct{}
	if m.ctx.Err() == nil {
		reported = s.requestPoll(m)
	}
	s.publish()
	s.mu.Unlock()
	if reported == nil {
		return
	}
	select {
	case <-reported:
	case <-m.ctx.Done():
	}
}

// claim takes a Mac for a long action. Only one of them runs there at a time.
func (s *Service) claim(m *machine, job string) (release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.job != "" || job == "clean" && m.pulls > 0 {
		return nil, errBusyMac
	}
	if s.update.handed && (job == "install" || job == "update") {
		return nil, errUpdating
	}
	if s.update.handed && job == "start" {
		return nil, fail("busy", "The app is about to restart with a new version.")
	}
	m.job = job
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		m.job = ""
	}, nil
}

func (s *Service) refresh(in oneMac) error {
	s.mu.Lock()
	var waits []<-chan struct{}
	for alias, m := range s.macs {
		if in.Mac != "" && alias != in.Mac {
			continue
		}
		// "Try again" says that it is looking.
		if in.Mac != "" && (m.last.Mode == "noanswer" || m.last.Mode == "keychanged") {
			m.last.Mode = "checking"
		}
		waits = append(waits, s.requestPoll(m))
	}
	s.publish()
	s.mu.Unlock()
	for _, w := range waits {
		select {
		case <-w:
		case <-s.ctx.Done():
		}
	}
	return nil
}

func (s *Service) control(alias, cmd string) error {
	m, err := s.machine(alias)
	if err != nil {
		return err
	}
	err = s.short(m, func(ctx context.Context) error { return s.client(m).Control(ctx, cmd) })
	s.after(m)
	return err
}

var errLidOpen = fail("lidopen", "That Mac may have its lid open: ending maintenance would stop everything there.")

// resume ends maintenance, which on a Mac with its lid open kills its owner's
// session. What was last heard may be old, so unless the person already said
// yes, the daemon there looks at the lid as it ends it. Anything that keeps
// that from being done may hide an open lid, except not reaching the Mac, or
// reaching one that may be another.
func (s *Service) resume(in struct {
	Mac       string
	Confirmed bool
}) error {
	if in.Confirmed {
		return s.control(in.Mac, "on")
	}
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	err = s.short(m, func(ctx context.Context) error {
		err := s.client(m).OnIfClosed(ctx)
		switch {
		case err == nil:
			return nil
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return remote.ErrNoAnswer
		case errors.Is(err, remote.ErrNoAnswer), errors.Is(err, remote.ErrKeyChanged):
			return err
		}
		return errLidOpen
	})
	s.after(m) // shows what was found
	return err
}

func (s *Service) output(in oneJob) (any, error) {
	m, err := s.machine(in.Mac)
	if err != nil {
		return nil, err
	}
	if in.Job == "" {
		return nil, fail("failed", "Name a job.")
	}
	var text string
	err = s.short(m, func(ctx context.Context) (err error) {
		text, err = s.client(m).Output(ctx, in.Job, outputLines)
		return err
	})
	return struct {
		Text string `json:"text"`
	}{text}, err
}

// folder is a project folder as typed: absolute, or under ~.
func folder(typed string) (string, error) {
	dir := strings.TrimSpace(typed)
	if rest, ok := strings.CutPrefix(dir, "~"); ok && (rest == "" || rest[0] == '/') {
		home, err := homedir.Dir()
		if err != nil {
			return "", err
		}
		dir = home + rest
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !filepath.IsAbs(dir) {
		return "", fail("nofolder", "There is no such folder on your Mac.")
	}
	return filepath.Clean(dir), nil
}

func (s *Service) startJob(in struct {
	Mac, Folder, Command string
	MemoryGB             float64
	Image                string
	Keep                 bool
}) (any, error) {
	m, err := s.machine(in.Mac)
	if err != nil {
		return nil, err
	}
	dir, err := folder(in.Folder)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Command) == "" {
		return nil, fail("failed", "Write the command to run.")
	}
	s.mu.Lock()
	outdated := m.last.Mode == "outdated"
	s.mu.Unlock()
	if outdated {
		return nil, fail("blocked", "The tentacles on that Mac is too old. Update it first.")
	}
	release, err := s.claim(m, "start")
	if err != nil {
		return nil, err
	}
	defer release()
	c := s.client(m)
	c.Dir, c.Memory = dir, max(in.MemoryGB, 0)
	c.Image, c.Keep = strings.TrimSpace(in.Image), in.Keep
	q, err := c.QueueJob(m.ctx, remote.ShellCommand(in.Command))
	s.after(m)
	if err != nil {
		return nil, err
	}
	return struct {
		Job   string `json:"job"`
		State string `json:"state"`
		Why   string `json:"why,omitempty"`
	}{q.Name, q.State, q.Why}, nil
}

func (s *Service) cancelJob(in oneJob) error {
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	s.mu.Lock()
	m.cancelling[in.Job] = true // it takes up to 10 s there
	s.changedMac(m)
	s.mu.Unlock()
	err = s.short(m, func(ctx context.Context) error { return s.client(m).CancelJob(ctx, in.Job) })
	if err != nil {
		s.mu.Lock()
		delete(m.cancelling, in.Job)
		s.mu.Unlock()
	}
	s.after(m)
	return err
}

// copiable is what a path brought back may look like: see remote.PullTo.
func copiable(path string) bool {
	return filepath.IsLocal(path) && filepath.Clean(path) != "." && !strings.ContainsAny(path, " '\"\\$`*?[]()&;|<>\n")
}

func (s *Service) pull(in struct{ Mac, Job, Folder, Path string }) (any, error) {
	m, err := s.machine(in.Mac)
	if err != nil {
		return nil, err
	}
	dir, err := folder(in.Folder)
	if err != nil {
		return nil, err
	}
	if !copiable(in.Path) {
		return nil, fail("badpath", "Use a path inside the project, such as dist or model.pt.")
	}
	s.mu.Lock()
	i := slices.IndexFunc(m.last.Jobs, func(j Job) bool { return j.Name == in.Job })
	project := ""
	if i >= 0 {
		project = m.last.Jobs[i].Project
	}
	busy := m.job == "clean"
	if project != "" && !busy {
		m.pulls++
	}
	s.mu.Unlock()
	switch {
	case project == "":
		return nil, fail("failed", "That job is not on the list any more.")
	case busy:
		return nil, errBusyMac
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		m.pulls--
	}()
	c := s.client(m)
	c.Dir, c.Job = dir, in.Job
	if err := c.PullTo(m.ctx, project, in.Path); err != nil {
		return nil, err
	}
	return struct {
		Folder string `json:"folder"`
	}{tilde(dir)}, nil
}

func (s *Service) cleanJobs(in struct {
	Mac      string
	Projects bool
}) error {
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	release, err := s.claim(m, "clean")
	if err != nil {
		return err
	}
	defer release()
	// Project copies take a while to delete, so this does not wait in line.
	err = within(m.ctx, s.d.CleanLimit, func(ctx context.Context) error {
		return s.client(m).CleanJobs(ctx, in.Projects)
	})
	s.after(m)
	return err
}

// checkExtensions runs the check of one extension, or of all installed ones.
// It runs beside the polls: a check may start a container.
func (s *Service) checkExtensions(in struct{ Mac, Name string }) error {
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	s.mu.Lock()
	names := m.installed
	if in.Name != "" {
		names = []string{in.Name}
	}
	before := map[string]string{}
	var ask []string
	for _, n := range names {
		if was := m.checks[n]; was != "installing" && was != "checking" {
			before[n], m.checks[n] = was, "checking"
			ask = append(ask, n)
		}
	}
	s.publish()
	s.mu.Unlock()
	if len(ask) == 0 {
		return nil
	}
	var checks []remote.Check
	// One that hangs would say "checking" for good.
	err = within(m.ctx, s.d.CheckLimit, func(ctx context.Context) (err error) {
		checks, err = s.client(m).CheckExtensions(ctx, ask...)
		return err
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range ask {
		if m.checks[n] == "checking" {
			m.checks[n] = before[n]
		}
	}
	if err == nil {
		for _, c := range checks {
			m.checks[c.Name] = map[bool]string{true: "ok", false: "fails"}[c.OK]
			m.logs[c.Name] = c.Log
			if c.OK { // the check started what it needs
				m.forgetStopped(c.Name)
				delete(s.sent, stoppedID(m.alias, c.Name))
			}
		}
		m.gen++
	}
	s.publish()
	return err
}

func (m *machine) forgetStopped(name string) {
	m.stopped = slices.DeleteFunc(slices.Clone(m.stopped), func(n string) bool { return n == name })
}

func (s *Service) script(name string) (extensions.Extension, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.catalog, func(e extensions.Extension) bool { return e.Name == name }); i >= 0 {
		return s.catalog[i], nil
	}
	return extensions.Extension{}, fail("failed", "There is no extension called "+name+" on this Mac.")
}

func (s *Service) installExtension(in secretM) error {
	defer clear(in.Password)
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	e, err := s.script(in.Name)
	if err != nil {
		return err
	}
	release, err := s.claim(m, "install")
	if err != nil {
		return err
	}
	defer release()

	log := &logTail{}
	c := s.client(m)
	c.Password = in.Password.copy
	// Only now does it show as under way: the window closes its password
	// dialog at that sign.
	c.Accepted = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		m.checks[e.Name], m.logs[e.Name] = "installing", log.String()
		s.publish()
	}
	c.Out = writer(func(p []byte) {
		log.Write(p)
		s.mu.Lock()
		defer s.mu.Unlock()
		if m.checks[e.Name] == "installing" {
			m.logs[e.Name] = log.String()
			s.publish()
		}
	})
	err = c.Extend(m.ctx, e.Name, e.Script, nil)

	s.mu.Lock()
	switch {
	case err == nil:
		m.checks[e.Name] = "ok"
		delete(m.logs, e.Name)
		m.forgetStopped(e.Name)
		if !slices.Contains(m.installed, e.Name) {
			m.installed = append(slices.Clone(m.installed), e.Name)
		}
	case errors.Is(err, remote.ErrPassword), errors.Is(err, remote.ErrNotAdmin):
		delete(m.checks, e.Name)
		delete(m.logs, e.Name)
	default:
		m.checks[e.Name], m.logs[e.Name] = "fails", log.String()
	}
	s.changedMac(m)
	s.mu.Unlock()
	s.after(m)
	return err
}

// updateMac installs this version there, which also repairs the guard.
func (s *Service) updateMac(in secretM) error {
	defer clear(in.Password)
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	release, err := s.claim(m, "update")
	if err != nil {
		return err
	}
	defer release()

	under := false
	s.mu.Lock()
	m.updateFailed = false
	s.mu.Unlock()
	c := s.client(m)
	c.Password = in.Password.copy
	c.Accepted = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		under, m.updating = true, true
		s.publish()
	}
	err = c.Deploy(m.ctx)

	s.mu.Lock()
	m.updating = false
	m.updateFailed = under && err != nil && !errors.Is(err, remote.ErrPassword) && !errors.Is(err, remote.ErrNotAdmin)
	s.changedMac(m)
	s.mu.Unlock()
	s.after(m)
	return err
}

// writeList changes macs.json and what is known. files is taken here.
func (s *Service) writeList(change func(*macs.List) error) error {
	s.files.Lock()
	defer s.files.Unlock()
	path, err := macs.DefaultPath()
	if err != nil {
		return err
	}
	l, err := macs.Load(path)
	if err != nil {
		return err
	}
	if err := change(l); err != nil {
		return err
	}
	if err := l.Save(path); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apply(l)
	s.publish()
	return nil
}

func (s *Service) removeMac(in oneMac) error {
	s.mu.Lock()
	busy := s.macs[in.Mac] != nil && s.macs[in.Mac].job != ""
	s.mu.Unlock()
	if busy {
		return errBusyMac
	}
	return s.writeList(func(l *macs.List) error { return l.Remove(in.Mac) })
}

func (s *Service) createExtension(in struct{ Name string }) (any, error) {
	dir, err := extensions.Dir()
	if err != nil {
		return nil, err
	}
	file, err := extensions.Create(dir, in.Name)
	switch {
	case errors.Is(err, fs.ErrExist):
		return nil, fail("taken", "You already have an extension called "+in.Name+".")
	case err != nil && file == "":
		return nil, fail("badname", err.Error())
	case err != nil:
		return nil, err
	}
	s.look()
	s.mu.Lock()
	s.publish()
	s.mu.Unlock()
	return struct {
		File string `json:"file"`
	}{file}, nil
}

func (s *Service) checkUpdate(none) error {
	if s.d.Updater == nil {
		return fail("failed", "This copy of the app does not update itself.")
	}
	s.mu.Lock()
	s.update.checking, s.update.looked = true, s.d.Now()
	s.publish()
	s.mu.Unlock()
	s.lookForUpdate(s.ctx, true)
	return nil
}

func (s *Service) installUpdate(none) error {
	if s.d.Updater == nil {
		return fail("failed", "This copy of the app does not update itself.")
	}
	s.mu.Lock()
	busy := s.setup != nil && s.setup.busy
	for _, m := range s.macs {
		busy = busy || m.job != "" || m.pulls > 0
	}
	s.mu.Unlock()
	if busy {
		return fail("busy", "The app is still working on a Mac. Update when that is done.")
	}
	if err := s.d.Updater.Start(func(release string) error { return s.handOver(true, release) }); err != nil {
		return err
	}
	s.look()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publish()
	return nil
}

func (s *Service) setSettings(in struct{ AutoUpdate, OpenAtLogin, Notify *bool }) error {
	s.files.Lock()
	defer s.files.Unlock()
	if in.OpenAtLogin != nil && s.loginAllowed() {
		if err := s.d.SetLoginItem(*in.OpenAtLogin); err != nil {
			return err
		}
	}
	login := s.loginAllowed() && s.d.LoginItem()
	s.mu.Lock()
	for _, c := range []struct{ from, to *bool }{
		{in.AutoUpdate, &s.cfg.AutoUpdate}, {in.OpenAtLogin, &s.cfg.OpenAtLogin}, {in.Notify, &s.cfg.Notify},
	} {
		if c.from != nil {
			*c.to = *c.from
		}
	}
	s.loginItem = login
	cfg := s.cfg
	s.publish()
	s.mu.Unlock()
	return cfg.save()
}

func (s *Service) openNotificationSettings(none) error {
	s.d.OpenURL(s.d.NotificationSettings)
	return nil
}

var errNoClaude = fail("failed", "Claude cannot be connected from this copy of the app.")

// refreshClaude shows what an action did to the Claude apps.
func (s *Service) refreshClaude() {
	c := s.claudeState()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claude = c
	s.publish()
}

func (s *Service) claudeError(err error) error {
	s.refreshClaude()
	if err != nil && s.d.Claude.State() == "bad" {
		return fail("badconfig", err.Error())
	}
	return err
}

func claudeDoes(f func(ClaudeApps) error) func(*Service, none) error {
	return func(s *Service, _ none) error {
		if s.d.Claude == nil {
			return errNoClaude
		}
		return s.claudeError(f(s.d.Claude))
	}
}

func (s *Service) connectCode(none) error {
	if s.d.Claude == nil {
		return errNoClaude
	}
	err := s.d.Claude.ConnectCode(s.d.Skill)
	s.refreshClaude()
	return err
}

func (s *Service) testDesktop(none) (any, error) {
	if s.d.Claude == nil {
		return nil, errNoClaude
	}
	testing := func(on bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.testing = on
		s.publish()
	}
	testing(true)
	defer testing(false)
	n, err := s.d.Claude.Test(s.ctx)
	if err != nil {
		return nil, err
	}
	return struct {
		Macs int `json:"macs"`
	}{n}, nil
}

func (s *Service) showDesktopConfig(none) error {
	if s.d.Claude == nil {
		return errNoClaude
	}
	s.d.Reveal(s.d.Claude.ConfigPath())
	return nil
}

func (s *Service) lookForClaude(none) error {
	s.refreshClaude()
	return nil
}

func (s *Service) signIn(in struct{ Mac, Token string }) error {
	m, err := s.machine(in.Mac)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(in.Token)
	if token == "" || strings.ContainsFunc(token, unicode.IsSpace) {
		return fail("badtoken", "Paste the whole token.")
	}
	// Claude Code takes a while to answer, so this does not wait in line.
	release, err := s.claim(m, "signin")
	if err != nil {
		return err
	}
	defer release()
	err = s.client(m).SignIn(m.ctx, token)
	s.after(m)
	return err
}

// open shows the window at a place. mu is held.
func (s *Service) open(to Show) {
	to.ID = s.show.ID + 1
	s.show, s.opened = to, s.d.Now()
	s.publish()
	s.effect(s.d.HidePopover)
	s.effect(s.d.ShowWindow)
}

func (s *Service) openWindow(in Show) error {
	if !slices.Contains([]string{"mac", "claude", "setup"}, in.View) {
		return fail("failed", "There is no such page.")
	}
	s.mu.Lock()
	s.open(in)
	s.mu.Unlock()
	return nil
}

// Open shows where a clicked notification points.
func (s *Service) Open(payload string) {
	to, ok := parsePayload(payload)
	s.mu.Lock()
	defer s.mu.Unlock()
	// One of a Mac that is gone would open its dialog for another.
	if !ok || to.Mac != "" && s.macs[to.Mac] == nil {
		to = Show{View: "mac"}
	}
	s.open(to)
}

func (s *Service) popoverHeight(in struct{ Height int }) error {
	if in.Height > 0 {
		s.d.SetPopoverHeight(in.Height)
	}
	return nil
}
