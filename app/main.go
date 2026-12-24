// Prototype: icon, popover, window and quitting.
package main

import (
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"tentacles/internal/menubar"
)

//go:embed proto
var files embed.FS

func main() {
	assets, _ := fs.Sub(files, "proto")
	var ctx context.Context
	menubar.Install(func(e menubar.Event) {
		log.Printf("event %d window=%t popover=%t dock=%t", e, menubar.WindowVisible(), menubar.PopoverVisible(), menubar.InDock())
		if e == menubar.Quit {
			runtime.Quit(ctx)
		}
	})
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		log.Printf("%s %s %s", r.Method, r.URL.Path, b)
		if r.URL.Path == "/api/open" {
			menubar.ShowWindow(1180, 840)
		}
		fmt.Fprintf(w, "Go answered %s", b)
	})
	err := wails.Run(&options.App{
		Title: "tentacles", Width: 1180, Height: 840, StartHidden: true,
		AssetServer: &assetserver.Options{Assets: assets, Handler: api},
		OnStartup: func(c context.Context) {
			ctx = c
			quit = func() { runtime.Quit(c) }
			menubar.Start("wails://wails/popover.html", 400, 640)
			menubar.SetIcon(menubar.Icon{Jobs: 2, Label: "tentacles, 2 jobs running"})
			if os.Getenv("PROTO_SCRIPT") != "" {
				go script()
			}
		},
		OnShutdown: func(context.Context) { log.Print("shutdown") },
	})
	log.Print("run returned ", err)
}

var quit func()

func script() {
	step := func(n string, f func()) {
		time.Sleep(time.Second)
		f()
		time.Sleep(700 * time.Millisecond)
		menubar.Snapshot(os.Getenv("PROTO_SCRIPT") + "/" + n)
		time.Sleep(400 * time.Millisecond)
		log.Printf("step %s window=%t popover=%t dock=%t", n, menubar.WindowVisible(), menubar.PopoverVisible(), menubar.InDock())
	}
	step("start", func() {})
	step("popover", menubar.ClickIcon)
	step("popover closed", menubar.ClickIcon)
	step("window", func() { menubar.ShowWindow(1180, 840) })
	step("both", menubar.ClickIcon)
	step("needs you", func() { menubar.HidePopover(); menubar.SetIcon(menubar.Icon{NeedsYou: true, Label: "tentacles needs you"}) })
	step("dimmed", func() { menubar.SetIcon(menubar.Icon{Dimmed: true, Label: "tentacles, no Mac"}) })
	step("hide window", menubar.HideWindow)
	step("popover again", menubar.ClickIcon)
	quit()
}
