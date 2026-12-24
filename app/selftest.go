//go:build selftest

package main

// A build for checking the real app without a person: it follows the steps in
// TENTACLES_SELFTEST, one per line, and saves pictures of itself. It is never
// released.

import (
	"bytes"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tentacles/internal/desktop"
	"tentacles/internal/menubar"
)

// selftesting keeps macOS from asking the person at the Mac about notifications.
const selftesting = true

func selftest(a *app) {
	steps, err := os.ReadFile(os.Getenv("TENTACLES_SELFTEST"))
	if err != nil {
		return
	}
	dir := filepath.Dir(os.Getenv("TENTACLES_SELFTEST"))
	go func() {
		for _, line := range strings.Split(strings.TrimSpace(string(steps)), "\n") {
			verb, rest, _ := strings.Cut(line, " ")
			switch verb {
			case "wait":
				d, _ := time.ParseDuration(rest)
				time.Sleep(d)
			case "click":
				menubar.ClickIcon()
			case "close":
				menubar.HideWindow()
			case "snap":
				menubar.Snapshot(filepath.Join(dir, rest))
				time.Sleep(500 * time.Millisecond)
			case "js": // js <popover or window> <script>: runs in the real page
				where, script, _ := strings.Cut(rest, " ")
				log.Printf("selftest: js: %s", menubar.RunJS(where == "popover", script))
			case "call": // call <action> <json>
				name, body, _ := strings.Cut(rest, " ")
				w := httptest.NewRecorder()
				a.service(func(s *desktop.Service) {
					s.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/api/"+name, bytes.NewBufferString(body)))
				})
				log.Printf("selftest: %s: %d %s", name, w.Code, strings.TrimSpace(w.Body.String()))
			case "quit":
				a.quit()
			}
			log.Printf("selftest: %s | window=%t popover=%t", line, menubar.WindowVisible(), menubar.PopoverVisible())
		}
	}()
}
