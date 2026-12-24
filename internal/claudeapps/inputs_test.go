package claudeapps

import (
	"errors"
	"strings"
	"testing"
)

// Configurations that are unusual but real: each is either kept whole or
// refused and left alone.
func TestUnusualConfigs(t *testing.T) {
	for name, c := range map[string]struct {
		body    string
		refused bool
		keeps   []string
	}{
		"same server twice": {body: `{"mcpServers":{"n":{"command":"a"},"n":{"command":"b"}}}`, keeps: []string{`"a"`, `"b"`}},
		"odd numbers":       {body: `{"a":1e400,"b":-0,"c":1.0,"d":12345678901234567890,"mcpServers":{}}`, keeps: []string{"1e400", "-0", "1.0", "12345678901234567890"}},
		"escapes":           {body: `{"k":"\ud83d\ude00 \/ \u00e9","mcpServers":{}}`, keeps: []string{`\ud83d\ude00 \/ \u00e9`}},
		"null servers":      {body: `{"mcpServers":null}`},
		"byte order mark":   {body: "\ufeff{\"mcpServers\":{}}", refused: true},
		"comment":           {body: "{// hi\n\"mcpServers\":{}}", refused: true},
		"null":              {body: `null`, refused: true},
		"servers as text":   {body: `{"mcpServers":"x"}`, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := setup(t)
			write(t, a.ConfigPath(), c.body, 0o600)
			err := a.Connect()
			got := read(t, a.ConfigPath())
			if c.refused {
				if !errors.Is(err, ErrBadConfig) || got != c.body {
					t.Fatalf("err %v\n%s", err, got)
				}
				return
			}
			if err != nil || a.State() != "on" {
				t.Fatalf("err %v\n%s", err, got)
			}
			for _, s := range c.keeps {
				if !strings.Contains(got, s) {
					t.Errorf("lost %s:\n%s", s, got)
				}
			}
			if b := backups(t, a); len(b) != 1 || read(t, b[0]) != c.body {
				t.Errorf("backups = %v", b)
			}
		})
	}
}
