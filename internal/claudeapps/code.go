package claudeapps

import (
	"os"
	"path/filepath"

	"tentacles/skill"
)

func (a *Apps) skillPath() string {
	return filepath.Join(a.Home, ".claude", "skills", "tentacles", "SKILL.md")
}

// CodeState is missing (Claude Code never ran here), off or on.
func (a *Apps) CodeState() string {
	if _, err := os.Stat(a.skillPath()); err == nil {
		return "on"
	}
	if _, err := os.Stat(filepath.Join(a.Home, ".claude")); err != nil {
		return "missing"
	}
	return "off"
}

// ConnectCode installs the skill. A different file already there is kept.
func (a *Apps) ConnectCode(body []byte) error {
	return skill.Install(a.skillPath(), body)
}

// DisconnectCode removes the skill we install. A file that is not it is kept
// under a .bak name.
func (a *Apps) DisconnectCode() error {
	return skill.Remove(a.skillPath(), a.Skill)
}
