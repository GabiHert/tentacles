package desktop

import (
	"context"
	"log"
	"net"
	"os"
	"reflect"
	"time"
)

// Deps is what the service is given. The app passes macOS and the real
// packages; tests and the dev server pass stand-ins. A nil function does
// nothing.
type Deps struct {
	Version string // of the app, without the v; "dev" for a local build
	// Binary is the plain tentacles command: what is copied to a Mac, and what
	// answers ssh's password question.
	Binary string
	// Exe is the program that is running. Empty means os.Executable().
	Exe string

	Notify               func(Notification)
	SetIcon              func(Icon)
	ShowWindow           func()
	HidePopover          func()
	SetPopoverHeight     func(int)
	Visible              func() bool // a window or the popover is on screen
	LoginItem            func() bool
	SetLoginItem         func(bool) error
	NotificationsBlocked func() bool
	OpenURL              func(string)
	Reveal               func(path string) // shows a file in Finder
	CopyText             func(string)
	Offline              func() bool // nil looks at the network interfaces
	UselessCable         func() bool // a cable to another Mac makes no network

	Updater Updater    // nil: the app never updates
	Claude  ClaudeApps // nil: no Claude app is installed
	// ClaudeConfig is the JSON another MCP app needs, and Skill the file that
	// Claude Code gets.
	ClaudeConfig string
	Skill        []byte
	// NotificationSettings is the System Settings page for this app.
	NotificationSettings string

	Now func() time.Time
	Log func(format string, args ...any)

	// The timings below are for tests; zero means what the app uses.
	Tick        time.Duration // how often the loop looks around: 1 s
	Wait        time.Duration // how long the state waits for a change: 20 s
	PasswordTTL time.Duration // how long a setup keeps its password: 15 min
	CheckLimit  time.Duration // for the checks of extensions: 2 min
	CleanLimit  time.Duration // for deleting jobs: 10 min

	// installed lets a test have a login item with TENTACLES_HOME set.
	installed bool
}

// Updater is what the app needs of internal/update.
type Updater interface {
	Status() UpdateStatus
	Check(context.Context) (UpdateStatus, error)
	// Start downloads, verifies and installs in the background. ready is
	// called with the new app verified and its release: it returns when the
	// running one may be replaced, or why it may not.
	Start(ready func(release string) error) error
}

// UpdateStatus is where the updater is.
type UpdateStatus struct {
	// State is idle, checking, downloading, verifying, installing or failed.
	State  string
	Latest string // the newest release known, without the v
	Newer  bool   // than the running app
	Error  string // why it failed: signature, network or other
}

// ClaudeApps is what the app needs of internal/claudeapps.
type ClaudeApps interface {
	State() string     // of Claude Desktop: off, restart, on, moved, bad or missing
	CodeState() string // of Claude Code: off, on or missing
	Connect() error
	Disconnect() error
	Restart() error
	Test(context.Context) (int, error)
	ConfigPath() string
	ConnectCode(skill []byte) error
	DisconnectCode() error
}

func (d *Deps) fill() {
	def(&d.Now, time.Now)
	def(&d.Log, log.Printf)
	def(&d.Notify, func(Notification) {})
	def(&d.SetIcon, func(Icon) {})
	def(&d.ShowWindow, func() {})
	def(&d.HidePopover, func() {})
	def(&d.SetPopoverHeight, func(int) {})
	def(&d.Visible, func() bool { return false })
	def(&d.LoginItem, func() bool { return false })
	def(&d.SetLoginItem, func(bool) error { return nil })
	def(&d.NotificationsBlocked, func() bool { return false })
	def(&d.OpenURL, func(string) {})
	def(&d.Reveal, func(string) {})
	def(&d.CopyText, func(string) {})
	def(&d.Offline, offline)
	def(&d.UselessCable, func() bool { return false })
	if d.Exe == "" {
		d.Exe, _ = os.Executable()
	}
	if d.NotificationSettings == "" {
		d.NotificationSettings = "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=tech.bhlabs.tentacles"
	}
	for _, t := range []struct {
		d   *time.Duration
		def time.Duration
	}{{&d.Tick, time.Second}, {&d.Wait, 20 * time.Second}, {&d.PasswordTTL, 15 * time.Minute},
		{&d.CheckLimit, 2 * time.Minute}, {&d.CleanLimit, 10 * time.Minute}} {
		if *t.d == 0 {
			*t.d = t.def
		}
	}
}

// def sets a function that was left out.
func def[F any](f *F, fallback F) {
	if reflect.ValueOf(*f).IsNil() {
		*f = fallback
	}
}

// offline is true without an interface that is up, not loopback and has a
// routable address.
func offline() bool {
	all, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
				return false
			}
		}
	}
	return true
}
