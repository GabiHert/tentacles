// Command tentacles-devserver serves the built screens and the real service on
// 127.0.0.1, against fake Macs. It is for working on the app in a browser and
// is never in the bundle.
//
//	TENTACLES_HOME=$(mktemp -d) go run ./cmd/tentacles-devserver
//
// jobs@garage-mac.local is there to be added.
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

	"tentacles/internal/desktop"
	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/remote"
)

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
	if err := fakemac.Seed(world, home); err != nil {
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
	fmt.Printf("window   http://%s/\npopover  http://%s/popover.html\nThe fake Macs take the password %q.\n", l.Addr(), l.Addr(), fakemac.Password)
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
