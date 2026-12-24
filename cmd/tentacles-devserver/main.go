// Command tentacles-devserver serves the built screens and the real service on
// 127.0.0.1, against fake Macs. It is for working on the app in a browser and
// is never in the bundle.
//
//	TENTACLES_HOME=$(mktemp -d) go run ./cmd/tentacles-devserver
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tentacles/internal/desktop"
	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
	"tentacles/internal/remote"
	"tentacles/internal/report"
)

// password is what the fake Macs take.
const password = "jobs"

func main() {
	fakemac.Main() // this program is also the fake ssh and friends
	if socket := os.Getenv("TENTACLES_ASKPASS"); socket != "" {
		if err := remote.AskPass(socket, strings.Join(os.Args[1:], " "), os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "tentacles-devserver:", err)
		os.Exit(1)
	}
}

func run() error {
	port := flag.Int("port", 4811, "port on 127.0.0.1; 0 picks one")
	dist := flag.String("dist", "app/frontend/dist", "the built frontend")
	flag.Parse()

	home := os.Getenv("TENTACLES_HOME")
	if home == "" {
		return errors.New("set TENTACLES_HOME to a temporary folder: it never uses the real one")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	world, err := fakemac.New(filepath.Join(home, "fakemac"), self)
	if err != nil {
		return err
	}
	if err := os.Setenv("PATH", world.Path()); err != nil {
		return err
	}
	if err := seed(world, home); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	s := desktop.New(desktop.Deps{
		Version: "0.5.0", Binary: self,
		Visible:      func() bool { return true },
		Notify:       func(n desktop.Notification) { log.Printf("notification: %s | %s | %s", n.Title, n.Body, n.Button) },
		Updater:      &updater{},
		Claude:       &claude{desktop: "off", code: "off", config: filepath.Join(home, "claude_desktop_config.json")},
		ClaudeConfig: `{"mcpServers":{"tentacles":{"command":"/usr/local/bin/tentacles","args":["mcp"]}}}`,
		Skill:        []byte("fake skill\n"),
	})
	defer s.Close()

	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	api, files := s.Handler(), http.FileServer(http.Dir(*dist))
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only pages this server gave out may call it.
		if host, _, _ := net.SplitHostPort(r.Host); host != "127.0.0.1" && host != "localhost" ||
			r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})}
	fmt.Printf("window   http://%s/\npopover  http://%s/popover.html\nThe fake Macs take the password %q.\n", l.Addr(), l.Addr(), password)
	go func() {
		<-ctx.Done()
		s.Close() // releases who waits for the state
		server.Close()
	}()
	if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// seed makes three Macs on the first run, and a fourth that can be added:
// jobs@garage-mac.local.
func seed(w *fakemac.World, home string) error {
	path, err := macs.DefaultPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil // the last run's are kept
	}
	if err := w.SetLatest("0.5.0"); err != nil {
		return err
	}
	now := time.Now()
	mac := func(mode string) fakemac.Mac {
		history := make([]float64, 60)
		for i := range history {
			history[i] = float64(20 + (i*7)%40)
		}
		return fakemac.Mac{PasswordSum: fakemac.Sum(password), LetIn: true, Report: report.Report{
			Version: "0.5.0", Jobs: []report.Job{}, Extensions: []string{}, Claude: report.Claude{Installed: true},
			Status: &report.Status{Mode: "working", LidClosed: true, OnAC: true, Version: "0.5.0", Stats: &report.Stats{
				CPUPercent: 34, Cores: 10, MemoryUsed: 9 << 30, MemoryTotal: 16 << 30, DiskUsed: 5e9, DiskLimit: 20e9,
				DiskTotal: 500e9, UptimeSeconds: 93600, CPUHistory: history, MemoryHistory: history,
			}},
		}}
	}
	office := mac("working")
	office.Report.Extensions = []string{"orbstack"}
	office.Report.Jobs = []report.Job{
		{Name: "my-project-2", Project: "my-project", Command: []string{"sh", "-c", "npm ci && npm test"}, State: "running", Started: now.Add(-14 * time.Minute)},
		{Name: "api-1", Project: "api", Command: []string{"go", "test", "./..."}, State: "failed", ExitCode: 1, Started: now.Add(-2 * time.Hour), Ended: now.Add(-110 * time.Minute)},
	}
	office.Output = map[string]string{"my-project-2": "> my-project@1.0.0 test\n> vitest run\n", "api-1": "--- FAIL: TestServer\nFAIL\n"}

	studio := mac("stopped")
	studio.Report.Version, studio.Report.Status.Version = "0.4.0", "0.4.0"
	studio.Report.Status.Mode, studio.Report.Status.LidClosed = "stopped", false

	bedroom := mac("working")
	bedroom.Down = true

	garage := mac("working")
	garage.LetIn, garage.NotInstalled, garage.Report.Status, garage.Report.Version = false, true, nil, ""

	l := &macs.List{Macs: map[string]remote.Host{}}
	known := ""
	for _, m := range []struct {
		alias string
		mac   fakemac.Mac
	}{{"office", office}, {"studio", studio}, {"bedroom", bedroom}} {
		addr := m.alias + "-mac.local"
		if err := errors.Join(w.Add(addr, m.mac), l.Add(m.alias, "jobs@"+addr)); err != nil {
			return err
		}
		known += addr + " ssh-ed25519 " + fakemac.KeyBlob(addr) + "\n"
	}
	l.Default = "office"
	if err := w.Add("garage-mac.local", garage); err != nil {
		return err
	}
	ssh := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(ssh, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(ssh, "known_hosts"), []byte(known), 0o600); err != nil {
		return err
	}
	return l.Save(path)
}
