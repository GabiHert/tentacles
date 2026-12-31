package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"tentacles/internal/daemon"
	"tentacles/internal/extensions"
	"tentacles/internal/macs"
	"tentacles/internal/remote"
	"tentacles/internal/report"
)

// The test binary also stands for the command, when ssh asks it something.
func TestMain(m *testing.M) {
	if os.Getenv("TENTACLES_ASKPASS") != "" {
		main()
		return
	}
	// And for the command on a borrowed Mac, with a stand-in for its guard.
	if socket := os.Getenv("TEST_GUARD"); socket != "" {
		daemonSocket = socket
		main()
		return
	}
	os.Exit(m.Run())
}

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

// ssh runs the command with its question as the arguments.
func TestAnswersSSHBeforeReadingArguments(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "tentacles") // socket paths have a short limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(c).ReadString('\n')
		asked <- line
		io.WriteString(c, "s3cret")
	}()
	// A question that looks like a command of ours must not run as one.
	c := exec.Command(os.Args[0], "-m", "password:")
	c.Env = append(os.Environ(), "TENTACLES_ASKPASS="+l.Addr().String())
	out, err := c.Output()
	if err != nil || string(out) != "s3cret\n" || <-asked != "-m password:\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestEverythingIsKeptInTentaclesHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TENTACLES_HOME", dir)
	t.Setenv("HOME", t.TempDir()) // never the real one, even while this fails
	p, err := installSkill()
	if err != nil || p != filepath.Join(dir, ".claude", "skills", "tentacles", "SKILL.md") {
		t.Fatal(p, err)
	}
	if p, err = macs.DefaultPath(); err != nil || p != filepath.Join(dir, ".config", "tentacles", "macs.json") {
		t.Fatal(p, err)
	}
	if p, err = extensions.Dir(); err != nil || p != filepath.Join(dir, ".config", "tentacles", "extensions") {
		t.Fatal(p, err)
	}
	if capture(t, func() { err = run([]string{"job", "clean"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".tentacles", "jobs")); err != nil {
		t.Fatal(err)
	}
}

func TestTheSamplerKnowsAboutTheBattery(t *testing.T) {
	if newSampler(t.TempDir()).OnBattery == nil {
		t.Fatal("the daemon would walk the disk on battery")
	}
}

func TestTheConnectionInWords(t *testing.T) {
	for _, c := range []struct {
		by      remote.Connection
		useless bool
		want    string
	}{
		{remote.Cable, false, "cable"},
		{remote.Cable, true, "cable"},
		{remote.WiFi, false, "Wi-Fi"},
		{remote.WiFi, true, "Wi-Fi (the cable between the Macs makes no network: use a Thunderbolt one)"},
		{remote.Network, false, "network"},
		{"", false, "network"},
	} {
		if got := connectionText(c.by, c.useless); got != c.want {
			t.Errorf("%s: %q", c.by, got)
		}
	}
}
