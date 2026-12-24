package ctl

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"tentacles/internal/daemon"
	"tentacles/internal/policy"
)

type handler struct{ last string }

func (h *handler) On() (daemon.Status, error) {
	h.last = "on"
	return daemon.Status{Mode: policy.Stopped}, nil
}
func (h *handler) Off() (daemon.Status, error) {
	h.last = "off"
	return daemon.Status{Mode: policy.Maintenance}, nil
}
func (h *handler) Status() (daemon.Status, error) { return daemon.Status{}, nil }
func (h *handler) OnIfClosed() (daemon.Status, error) {
	h.last = "on-if-closed"
	return daemon.Status{Mode: policy.Maintenance}, daemon.ErrLidOpen
}

func TestRoundTrip(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "tentacles") // socket paths have a short limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "s")
	l, err := Listen(path, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	h := &handler{}
	go Serve(l, h)
	s, err := Call(path, "off")
	if err != nil || s.Mode != policy.Maintenance || h.last != "off" {
		t.Fatal(s, err, h.last)
	}
	if _, err := Call(path, "rm"); err == nil || errors.Is(err, ErrLidOpen) {
		t.Fatal("unknown command:", err)
	}
	if _, err := Call(path, "on-if-closed"); !errors.Is(err, ErrLidOpen) || h.last != "on-if-closed" {
		t.Fatal(err, h.last)
	}
}
