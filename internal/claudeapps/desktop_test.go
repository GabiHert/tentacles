package claudeapps

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMain lets the test binary stand in for "tentacles mcp".
func TestMain(m *testing.M) {
	switch os.Getenv("CLAUDEAPPS_FAKE_MCP") {
	case "serve":
		s := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "0"}, nil)
		mcp.AddTool(s, &mcp.Tool{Name: "list_macs"},
			func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]any, error) {
				return nil, map[string]any{"macs": []any{map[string]any{"mac": "office"}, map[string]any{"mac": "studio"}}}, nil
			})
		_ = s.Run(context.Background(), &mcp.StdioTransport{})
		os.Exit(0)
	case "hang":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeClaude stands for Claude Desktop. No test touches the real one.
type fakeClaude struct {
	installed, running, stubborn bool
	since                        time.Time
	quits, opens                 int
}

func (f *fakeClaude) app() App {
	return App{
		Installed: func() string {
			if f.installed {
				return "/Applications/Claude.app"
			}
			return ""
		},
		Running: func() (time.Time, bool) { return f.since, f.running },
		Quit: func() error {
			f.quits++
			if !f.stubborn {
				f.running = false
			}
			return nil
		},
		Open: func(string) error { f.opens++; f.running, f.since = true, time.Now(); return nil },
	}
}

func setup(t *testing.T) (*Apps, *fakeClaude) {
	t.Helper()
	home := t.TempDir()
	command := filepath.Join(home, "bin", "tentacles")
	write(t, command, "#!/bin/sh\n", 0o755)
	f := &fakeClaude{installed: true}
	return &Apps{Home: home, Command: command, App: f.app(), QuitWait: 300 * time.Millisecond}, f
}

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func backups(t *testing.T, a *Apps) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(filepath.Dir(a.ConfigPath()), "claude_desktop_config.backup-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const before = `{
  "zeta": 12345678901234567890,
  "mcpServers": {
    "notes": {
      "command": "npx",
      "args": [
        "<a&b>"
      ],
      "timeout": 1.50
    }
  },
  "alpha": true
}
`

func TestConnectKeepsEverythingElse(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), before, 0o640)

	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	cmd, _ := json.Marshal(a.Command)
	want := strings.Replace(before, "1.50\n    }\n", "1.50\n    },\n    \"tentacles\": {\n      \"command\": "+string(cmd)+
		",\n      \"args\": [\n        \"mcp\"\n      ]\n    }\n", 1)
	if got := read(t, a.ConfigPath()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	fi, _ := os.Stat(a.ConfigPath())
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %o", fi.Mode().Perm())
	}
	b := backups(t, a)
	if len(b) != 1 || read(t, b[0]) != before {
		t.Fatalf("backups = %v", b)
	}

	// Twice gives one entry, and nothing to back up.
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a.ConfigPath()); got != want {
		t.Fatalf("second connect changed the file:\n%s", got)
	}
	if n := len(backups(t, a)); n != 1 {
		t.Errorf("%d backups after a second connect", n)
	}

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a.ConfigPath()); got != before {
		t.Fatalf("disconnect:\n%s", got)
	}
	if n := len(backups(t, a)); n != 2 {
		t.Errorf("%d backups after disconnecting", n)
	}
}

func TestConnectKeepsTheEntrysOtherKeys(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), `{"mcpServers":{"tentacles":{"command":"/gone","env":{"A":"1"}},"z":{}}}`, 0o600)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	got := read(t, a.ConfigPath())
	env, z := strings.Index(got, `"env"`), strings.Index(got, `"z"`)
	if env < 0 || z < env || strings.Contains(got, "/gone") || strings.Count(got, `"tentacles": {`) != 1 {
		t.Fatalf("got:\n%s", got)
	}
}

func TestConnectWithoutAFile(t *testing.T) {
	for name, body := range map[string]*string{"absent": nil, "empty": new(string)} {
		t.Run(name, func(t *testing.T) {
			a, _ := setup(t)
			if body != nil {
				write(t, a.ConfigPath(), *body, 0o600)
			}
			if err := a.Connect(); err != nil {
				t.Fatal(err)
			}
			if a.State() != "on" {
				t.Fatalf("state = %s\n%s", a.State(), read(t, a.ConfigPath()))
			}
			// There is a copy of whatever file there was, blank or not.
			want := 0
			if body != nil {
				want = 1
			}
			if n := len(backups(t, a)); n != want {
				t.Errorf("%d backups, want %d", n, want)
			}
		})
	}
}

func TestBrokenConfigIsLeftAlone(t *testing.T) {
	for name, body := range map[string]string{
		"syntax": `{"a":`, "trailing": `{} {}`, "array": `[]`, "servers": `{"mcpServers": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := setup(t)
			write(t, a.ConfigPath(), body, 0o600)
			for _, f := range []func() error{a.Connect, a.Disconnect} {
				if err := f(); !errors.Is(err, ErrBadConfig) {
					t.Fatalf("err = %v", err)
				}
			}
			if read(t, a.ConfigPath()) != body || len(backups(t, a)) != 0 {
				t.Error("a broken file was touched")
			}
			if a.State() != "bad" {
				t.Errorf("state = %s", a.State())
			}
		})
	}
}

func TestSymlinkedConfigStaysALink(t *testing.T) {
	a, _ := setup(t)
	target := filepath.Join(a.Home, "dotfiles", "claude.json")
	write(t, target, `{}`, 0o600)
	if err := os.MkdirAll(filepath.Dir(a.ConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, a.ConfigPath()); err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(a.ConfigPath()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
	if !strings.Contains(read(t, target), "tentacles") {
		t.Error("the target was not changed")
	}
}

func TestState(t *testing.T) {
	a, f := setup(t)
	want := func(s string) {
		t.Helper()
		if got := a.State(); got != s {
			t.Fatalf("state = %s, want %s", got, s)
		}
	}
	f.installed = false
	want("missing")
	f.installed = true
	want("off")

	f.running, f.since = true, time.Now().Add(-time.Hour)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	want("restart")
	f.since = time.Now().Add(time.Second) // started after the change
	want("on")
	f.running = false
	want("on")

	// Claude rewriting its own file later does not ask for a restart.
	f.running, f.since = true, time.Now().Add(time.Second)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(a.ConfigPath(), later, later); err != nil {
		t.Fatal(err)
	}
	want("on")

	other := filepath.Join(a.Home, "other", "tentacles")
	write(t, other, "x", 0o755)
	write(t, a.ConfigPath(), `{"mcpServers":{"tentacles":{"command":"`+other+`","args":["mcp"]}}}`, 0o600)
	want("on")
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	want("moved")
}

func TestRestart(t *testing.T) {
	a, f := setup(t)
	f.running = true
	if err := a.Restart(); err != nil || f.quits != 1 || f.opens != 1 {
		t.Fatalf("err %v, quits %d, opens %d", err, f.quits, f.opens)
	}
	// An app that will not quit is left as it is.
	f.stubborn, f.opens = true, 0
	if err := a.Restart(); err == nil || f.opens != 0 {
		t.Fatalf("err %v, opens %d", err, f.opens)
	}
	f.running, f.stubborn, f.quits = false, false, 0
	if err := a.Restart(); err != nil || f.quits != 0 || f.opens != 1 {
		t.Fatalf("err %v, quits %d, opens %d", err, f.quits, f.opens)
	}
}

func TestIsolatedAppsNeverQuitTheRealClaude(t *testing.T) {
	t.Setenv("TENTACLES_HOME", t.TempDir())
	app := realApp(t.TempDir())
	if _, ok := app.Running(); ok {
		t.Error("an isolated run sees the real Claude")
	}
	if app.Quit() == nil || app.Open("/Applications/Claude.app") == nil {
		t.Error("an isolated run could quit or open the real Claude")
	}
}

func TestTestAsksTheConfiguredServer(t *testing.T) {
	a, _ := setup(t)
	self, _ := os.Executable()
	config := func(mode string) {
		write(t, a.ConfigPath(), `{"mcpServers":{"tentacles":{"command":"`+self+`","args":["mcp"],"env":{"CLAUDEAPPS_FAKE_MCP":"`+mode+`"}}}}`, 0o600)
	}
	config("serve")
	if n, err := a.Test(context.Background()); err != nil || n != 2 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	config("hang")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := a.Test(ctx); err == nil {
		t.Fatal("a silent server passed")
	}
	write(t, a.ConfigPath(), `{}`, 0o600)
	if _, err := a.Test(context.Background()); err == nil {
		t.Fatal("tested a server that is not configured")
	}
}

func TestOtherConfig(t *testing.T) {
	got := OtherConfig("/Applications/Tentacles.app/Contents/MacOS/tentacles")
	want := "{\n  \"mcpServers\": {\n    \"tentacles\": {\n      \"command\": \"/Applications/Tentacles.app/Contents/MacOS/tentacles\",\n      \"args\": [\"mcp\"]\n    }\n  }\n}"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}
