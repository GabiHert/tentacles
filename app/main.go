// Command app is Tentacles.app: the octopus in the menu bar, its popover and
// the window. What it knows and does is in internal/desktop; this only
// connects that to macOS.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tentacles/internal/claudeapps"
	"tentacles/internal/desktop"
	"tentacles/internal/home"
	"tentacles/internal/menubar"
	"tentacles/internal/native"
	"tentacles/internal/update"
	"tentacles/skill"
)

const (
	repo         = "GabiHert/tentacles"
	windowWidth  = 1180
	windowHeight = 840
	popoverWidth = 400
	// popoverHeight is until the popover says what it needs.
	popoverHeight = 640
)

// version is set by the build, as v1.2.3.
var version = "dev"

//go:embed all:frontend/dist
var dist embed.FS

func main() {
	if err := run(); err != nil {
		log.Fatal("tentacles: ", err)
	}
}

func run() error {
	cleanUp, err := setUp()
	if cleanUp != nil {
		defer cleanUp()
	}
	if err != nil {
		return err
	}
	assets, err := fs.Sub(dist, "frontend/dist")
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	command := filepath.Join(filepath.Dir(exe), "tentacles")
	claude, err := claudeapps.New(command)
	if err != nil {
		return err
	}

	a := &app{ready: make(chan struct{})}
	updater, err := a.updater()
	if err != nil {
		return err
	}
	deps := desktop.Deps{
		Version: strings.TrimPrefix(version, "v"), Binary: command,
		Notify: func(n desktop.Notification) { native.Notify(n.ID, n.Title, n.Body, n.Button, n.Payload) },
		SetIcon: func(i desktop.Icon) {
			menubar.SetIcon(menubar.Icon{Jobs: i.Jobs, NeedsYou: i.NeedsYou, Dimmed: i.Dimmed, Label: i.Label})
		},
		ShowWindow:           func() { menubar.ShowWindow(0, 0) },
		HidePopover:          menubar.HidePopover,
		SetPopoverHeight:     menubar.SetPopoverHeight,
		Visible:              a.visible,
		LoginItem:            native.LoginItem,
		SetLoginItem:         native.SetLoginItem,
		NotificationsBlocked: native.NotificationsBlocked,
		OpenURL:              native.OpenURL,
		Reveal:               native.Reveal,
		CopyText:             native.Copy,
		Claude:               claude,
		ClaudeConfig:         claudeapps.OtherConfig(command),
		Skill:                skill.File,
		NotificationSettings: native.NotificationSettings(),
	}
	if updater != nil { // a nil pointer in an interface is not nil
		deps.Updater = updater
	}

	title := "tentacles"
	if demo {
		title = "Tentacles Demo"
	}
	menubar.Install(a.event)
	return wails.Run(&options.App{
		Title: title, Width: windowWidth, Height: windowHeight, MinWidth: 820, MinHeight: 560,
		StartHidden:      true,
		BackgroundColour: options.NewRGB(0x0E, 0x15, 0x33),
		Menu:             a.menu(),
		Mac: &mac.Options{
			Appearance: mac.NSAppearanceNameDarkAqua,
			// WebKit's Tab key skips buttons unless told otherwise.
			Preferences: &mac.Preferences{TabFocusesLinks: mac.Enabled},
		},
		AssetServer: &assetserver.Options{Assets: assets, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a.service(func(s *desktop.Service) { s.Handler().ServeHTTP(w, r) })
		})},
		OnStartup: func(ctx context.Context) {
			menubar.Start("wails://wails/popover.html", popoverWidth, popoverHeight)
			a.start(ctx, desktop.New(deps))
		},
		OnShutdown: func(context.Context) { a.service((*desktop.Service).Close) },
	})
}

type app struct {
	ready chan struct{} // closed once ctx and s are set
	ctx   context.Context
	s     *desktop.Service
}

func (a *app) start(ctx context.Context, s *desktop.Service) {
	a.ctx, a.s = ctx, s
	close(a.ready)
	native.StartNotifications(desktop.Buttons, s.Open)
	if s.State().App.Settings.Notify && !selftesting {
		native.AskNotifications()
	}
	if len(s.State().Macs) == 0 {
		menubar.TogglePopover() // it says how to begin
	}
	selftest(a)
}

// service runs f once the service exists: the pages load before it does.
func (a *app) service(f func(*desktop.Service)) {
	<-a.ready
	f(a.s)
}

func (a *app) visible() bool { return menubar.WindowVisible() || menubar.PopoverVisible() }

func (a *app) event(e menubar.Event) {
	switch e {
	case menubar.PopoverShown, menubar.WindowShown:
		a.service((*desktop.Service).Shown)
	case menubar.Quit:
		a.quit()
	}
}

func (a *app) quit() {
	<-a.ready
	runtime.Quit(a.ctx)
}

// menu is what macOS shows while the window is open. Without Edit, Command-C
// and Command-V do nothing in the fields.
func (a *app) menu() *menu.Menu {
	m := menu.NewMenu()
	main := m.AddSubmenu("tentacles")
	main.AddText("Quit tentacles", keys.CmdOrCtrl("q"), func(*menu.CallbackData) { a.quit() })
	m.Append(menu.EditMenu())
	window := m.AddSubmenu("Window")
	window.AddText("Close Window", keys.CmdOrCtrl("w"), func(*menu.CallbackData) { menubar.HideWindow() })
	return m
}

var released = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// updater is nil in a local or demo build, which must not replace itself.
func (a *app) updater() (*updater, error) {
	if demo || !released.MatchString(version) {
		return nil, nil
	}
	h, err := home.Dir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(h, "Library", "Caches", "tech.bhlabs.tentacles")
	u := &updater{update.New(update.Deps{
		Version: version, AppName: "Tentacles", Executable: "Tentacles Menu Bar", Repo: repo,
		Quit: a.quit, Dir: filepath.Join(dir, "update"), LogPath: filepath.Join(dir, "update.log"),
	})}
	u.CleanLeftovers()
	return u, nil
}

// updater is internal/update in the words of internal/desktop.
type updater struct{ *update.Service }

func (u *updater) Status() desktop.UpdateStatus { return translate(u.Service.Status()) }

func (u *updater) Check(ctx context.Context) (desktop.UpdateStatus, error) {
	s, err := u.Service.Check(ctx)
	return translate(s), err
}

func translate(s update.Status) desktop.UpdateStatus {
	out := desktop.UpdateStatus{State: s.State, Error: s.Error}
	if s.Latest != nil {
		out.Latest, out.Newer = strings.TrimPrefix(s.Latest.Tag, "v"), !s.UpToDate
	}
	return out
}
