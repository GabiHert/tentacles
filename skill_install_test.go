package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"tentacles/skill"
)

// tentacles setup and add install the skill: a person's own file is kept.
func TestInstallSkillKeepsADifferentFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TENTACLES_HOME", home)
	path := filepath.Join(home, ".claude", "skills", "tentacles", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := installSkill()
	if err != nil || p != path {
		t.Fatal(p, err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, skill.File) {
		t.Error("the skill was not installed")
	}
	if b, _ := os.ReadFile(path + ".bak"); string(b) != "mine" {
		t.Errorf("kept = %q", b)
	}
}
