package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"tentacles/internal/daemon"
	"tentacles/internal/report"
)

// capture returns what f printed.
func capture(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	out := make(chan string)
	go func() { b, _ := io.ReadAll(r); out <- string(b) }()
	f()
	w.Close()
	return <-out
}

func TestReportPrintsOneJSONObject(t *testing.T) {
	t.Setenv("TENTACLES_HOME", t.TempDir())
	old := daemonSocket
	daemonSocket = filepath.Join(t.TempDir(), "none")
	defer func() { daemonSocket = old }()
	var err error
	out := capture(t, func() { err = run([]string{"report"}) })
	if err != nil {
		t.Fatal(err)
	}
	var r report.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out)
	}
	if r.Version != version || r.Status != nil || r.StatusError == "" {
		t.Fatal(out)
	}
	if run([]string{"-m", "office", "report"}) == nil || run([]string{"report", "x"}) == nil {
		t.Fatal("report takes nothing")
	}
}

// status prints what it always printed, whatever else the daemon now says.
func TestStatusPrintsAsBefore(t *testing.T) {
	out := capture(t, func() {
		printStatus(daemon.Status{Mode: "working", LidClosed: true, OnAC: true, Version: "v9",
			Stats: &report.Stats{Cores: 8}, Stops: []report.Stop{{Cause: "lid"}}})
	})
	if out != "mode: working\nlid: closed\npower: charger\n" {
		t.Fatalf("%q", out)
	}
}
