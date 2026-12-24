package extensions

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBuiltinsAreValid(t *testing.T) {
	all, err := List(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(all) != 3 {
		t.Fatal(all, err)
	}
	for _, e := range all {
		if e.Description == "" || e.Own {
			t.Errorf("%s: %+v", e.Name, e)
		}
		c := exec.Command("/bin/sh", "-n", "-c", e.Script)
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("%s: %s", e.Name, out)
		}
	}
}

func TestOwnExtensions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	for _, name := range []string{"orbstack", "node"} {
		if _, err := Create(dir, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Create(dir, "node"); err == nil {
		t.Fatal("overwrote an extension")
	}
	if _, err := Create(dir, "../x"); err == nil {
		t.Fatal("accepted a path")
	}
	got, settings, err := Choose(dir, []string{"orbstack", "SIZE=a=b c", "node"})
	if err != nil || len(got) != 2 || !got[0].Own || got[1].Name != "node" || settings[0] != [2]string{"SIZE", "a=b c"} {
		t.Fatal(got, settings, err)
	}
	for _, bad := range []string{"nope", "size=1", "A;id=1"} {
		if _, _, err := Choose(dir, []string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.sh"), []byte("echo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := List(dir); err == nil {
		t.Fatal("accepted a file with no functions")
	}
}

// running() of orbstack only asks: it never starts anything.
func TestOrbStackRunningOnlyAsks(t *testing.T) {
	all, err := List(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "orbstack.sh")
	app := filepath.Join(dir, "OrbStack.app")
	calls, code := filepath.Join(dir, "calls"), filepath.Join(dir, "code")
	orb := filepath.Join(app, "Contents", "MacOS", "bin", "orb")
	for _, e := range all {
		if e.Name == "orbstack" {
			err = os.WriteFile(script, []byte(e.Script), 0o600)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	up := func() bool {
		return exec.Command("/bin/sh", "-c", `. "$1"; app=$2; running`, "sh", script, app).Run() == nil
	}
	exit := func() int {
		c := exec.Command("/bin/sh", "-c", `. "$1"; app=$2; running`, "sh", script, app)
		c.Run()
		return c.ProcessState.ExitCode()
	}
	if up() {
		t.Error("an app that is not installed counts as running")
	}
	if err := os.MkdirAll(filepath.Dir(orb), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\necho \"$*\" >>'" + calls + "'\nexit \"$(cat '" + code + "')\"\n"
	if err := os.WriteFile(orb, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	// orb status exits 0 when running, 1 when stopped and 2 while starting.
	for status, want := range map[string]bool{"0": true, "1": false, "2": true} {
		if err := os.WriteFile(code, []byte(status), 0o600); err != nil {
			t.Fatal(err)
		}
		if up() != want {
			t.Errorf("orb status %s: running = %t", status, !want)
		}
	}
	// An orb that is killed says nothing: the status of the kill goes on.
	if err := os.WriteFile(code, []byte("137"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := exit(); got != 137 {
		t.Errorf("killed orb: running exits %d", got)
	}
	if b, _ := os.ReadFile(calls); string(b) != "status\nstatus\nstatus\nstatus\n" {
		t.Errorf("orb was run with %q", b)
	}
}
