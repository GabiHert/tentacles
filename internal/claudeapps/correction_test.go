package claudeapps

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tentacles/skill"
)

func TestDisconnectCodeKeepsAFileWeDidNotWrite(t *testing.T) {
	a, _ := setup(t)
	write(t, a.skillPath(), "the person's own skill", 0o644)
	if err := a.DisconnectCode(); err != nil {
		t.Fatal(err)
	}
	if a.CodeState() == "on" {
		t.Error("still connected")
	}
	if read(t, a.skillPath()+".bak") != "the person's own skill" {
		t.Error("the person's skill is gone")
	}
}

func TestNewKnowsTheSkillItInstalls(t *testing.T) {
	t.Setenv("TENTACLES_HOME", t.TempDir())
	a, err := New("/x/tentacles")
	if err != nil || !bytes.Equal(a.Skill, skill.File) {
		t.Fatalf("err %v, %d bytes", err, len(a.Skill))
	}
}

// Claude Desktop saves its own file while we are changing it.
func TestAChangeMadeMeanwhileIsNotLost(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), `{"mcpServers":{"old":{}}}`, 0o600)
	calls := 0
	err := a.change(func(s *object) error {
		if calls++; calls == 1 {
			write(t, a.ConfigPath(), `{"mcpServers":{"old":{},"added-by-claude":{}}}`, 0o600)
		}
		s.set(serverName, []byte(`{}`))
		return nil
	})
	got := read(t, a.ConfigPath())
	if err != nil || calls != 2 || !strings.Contains(got, "added-by-claude") || !strings.Contains(got, serverName) {
		t.Fatalf("err %v, %d calls\n%s", err, calls, got)
	}
	// One copy, of what was really replaced.
	b := backups(t, a)
	if len(b) != 1 || !strings.Contains(read(t, b[0]), "added-by-claude") {
		t.Errorf("backups = %v", b)
	}
}

func TestAFileThatKeepsChangingIsLeftAlone(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), `{}`, 0o600)
	calls := 0
	var last string
	err := a.change(func(s *object) error {
		calls++
		last = `{"n":` + strings.Repeat("1", calls) + `}`
		write(t, a.ConfigPath(), last, 0o600)
		s.set(serverName, []byte(`{}`))
		return nil
	})
	if !errors.Is(err, ErrBusy) || calls != 5 || read(t, a.ConfigPath()) != last {
		t.Fatalf("err %v, %d calls, file %s", err, calls, read(t, a.ConfigPath()))
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(a.ConfigPath()), "*"))
	if len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
	if _, err := os.Stat(a.stampPath()); err == nil {
		t.Error("stamped a change that was not made")
	}
}
