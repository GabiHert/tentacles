package main

// Stand-ins for the parts of macOS and GitHub the service would reach.

import (
	"context"
	"sync"
	"time"

	"tentacles/internal/desktop"
)

// updater has one release out, and "downloads" it for a few seconds.
type updater struct {
	mu      sync.Mutex
	latest  string
	started time.Time
}

func (u *updater) Status() desktop.UpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := desktop.UpdateStatus{State: "idle", Latest: u.latest, Newer: u.latest != ""}
	if !u.started.IsZero() && time.Since(u.started) < 5*time.Second {
		st.State = "downloading"
	}
	return st
}

func (u *updater) Check(context.Context) (desktop.UpdateStatus, error) {
	u.mu.Lock()
	u.latest = "0.5.1"
	u.mu.Unlock()
	return u.Status(), nil
}

// Start replaces nothing, so it never asks whether the app may be replaced.
func (u *updater) Start(func(string) error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.started = time.Now()
	return nil
}

type claude struct {
	mu            sync.Mutex
	desktop, code string
	config        string
}

func (c *claude) set(where *string, to string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	*where = to
	return nil
}

func (c *claude) State() string            { c.mu.Lock(); defer c.mu.Unlock(); return c.desktop }
func (c *claude) CodeState() string        { c.mu.Lock(); defer c.mu.Unlock(); return c.code }
func (c *claude) Connect() error           { return c.set(&c.desktop, "restart") }
func (c *claude) Disconnect() error        { return c.set(&c.desktop, "off") }
func (c *claude) Restart() error           { return c.set(&c.desktop, "on") }
func (c *claude) ConnectCode([]byte) error { return c.set(&c.code, "on") }
func (c *claude) DisconnectCode() error    { return c.set(&c.code, "off") }
func (c *claude) ConfigPath() string       { return c.config }

func (c *claude) Test(context.Context) (int, error) {
	time.Sleep(time.Second)
	return 3, nil
}
