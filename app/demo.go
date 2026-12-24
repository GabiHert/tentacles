//go:build demo

package main

// The demo is its own app, with its own name and identity. It shows fake Macs
// from a temporary home and never reads the real one. It is never released.

import (
	"os"
	"path/filepath"
	"strings"

	"tentacles/internal/desktop/fakemac"
)

const demo = true

// setUp runs before anything looks for the home folder. The program is also
// the fake ssh and friends, so those runs end here.
func setUp() (cleanUp func(), err error) {
	fakemac.Main()
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	home, err := os.MkdirTemp("", "tentacles-demo-")
	if err != nil {
		return nil, err
	}
	cleanUp = func() { os.RemoveAll(home) }
	if err := os.Setenv("TENTACLES_HOME", home); err != nil {
		return cleanUp, err
	}
	w, err := fakemac.New(filepath.Join(home, ".demo"), exe)
	if err != nil {
		return cleanUp, err
	}
	if err := os.Setenv("PATH", w.Path()); err != nil {
		return cleanUp, err
	}
	if err := w.SetLatest(strings.TrimPrefix(version, "v")); err != nil {
		return cleanUp, err
	}
	return cleanUp, fakemac.Seed(w, home)
}
