package claudeapps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCode(t *testing.T) {
	a, _ := setup(t)
	a.Skill = []byte("ours")
	skill := filepath.Join(a.Home, ".claude", "skills", "tentacles", "SKILL.md")
	want := func(s string) {
		t.Helper()
		if got := a.CodeState(); got != s {
			t.Fatalf("state = %s, want %s", got, s)
		}
	}
	want("missing")
	if err := os.MkdirAll(filepath.Join(a.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	want("off")
	for range 2 {
		if err := a.ConnectCode([]byte("ours")); err != nil {
			t.Fatal(err)
		}
	}
	want("on")
	if read(t, skill) != "ours" {
		t.Fatal("not written")
	}
	if _, err := os.Stat(skill + ".bak"); err == nil {
		t.Error("backed up our own file")
	}
	if err := a.DisconnectCode(); err != nil {
		t.Fatal(err)
	}
	want("off")
	if _, err := os.Stat(filepath.Dir(skill)); err == nil {
		t.Error("the empty folder is left")
	}
	if err := a.DisconnectCode(); err != nil {
		t.Fatal(err)
	}
}

func TestCodeKeepsADifferentFile(t *testing.T) {
	a, _ := setup(t)
	skill := filepath.Join(a.Home, ".claude", "skills", "tentacles", "SKILL.md")
	write(t, skill, "mine", 0o644)
	if err := a.ConnectCode([]byte("v1")); err != nil {
		t.Fatal(err)
	}
	// A later version does not overwrite the first copy kept.
	if err := a.ConnectCode([]byte("v2")); err != nil {
		t.Fatal(err)
	}
	if read(t, skill) != "v2" || read(t, skill+".bak") != "mine" || read(t, skill+".bak.2") != "v1" {
		t.Fatal("a file was lost")
	}
	a.Skill = []byte("v2")
	if err := a.DisconnectCode(); err != nil {
		t.Fatal(err)
	}
	if read(t, skill+".bak") != "mine" {
		t.Error("disconnecting removed more than SKILL.md")
	}
}
