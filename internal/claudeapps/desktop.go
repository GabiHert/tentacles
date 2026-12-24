// Package claudeapps connects tentacles to the Claude apps on this Mac: the MCP
// server in Claude Desktop's configuration and the skill for Claude Code.
package claudeapps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tentacles/internal/home"
	"tentacles/skill"
)

const serverName = "tentacles"

// ErrBadConfig means Claude Desktop's configuration is not the JSON expected,
// so it was left as it is.
var ErrBadConfig = errors.New("the Claude Desktop configuration is not valid JSON")

// ErrBusy means the configuration changed under us every time we tried.
var ErrBusy = errors.New("Claude Desktop kept changing its configuration, so nothing was changed. Try again in a moment.")

var errChanged = errors.New("the file changed")

// App is what the package needs to know and do about the Claude Desktop app.
type App struct {
	Installed func() string            // where Claude.app is, "" without it
	Running   func() (time.Time, bool) // since when it runs
	Quit      func() error             // asks it to quit, as a person would
	Open      func(path string) error
}

// Apps are the Claude apps of one person.
type Apps struct {
	Home     string // holds Library, .claude and .config
	Command  string // the real path of the tentacles command
	App      App
	QuitWait time.Duration // how long Restart waits for Claude to quit
	Skill    []byte        // the Claude Code skill we install
}

// New is for the person's own home, or TENTACLES_HOME. command is the real
// path of the tentacles command.
func New(command string) (*Apps, error) {
	dir, err := home.Dir()
	if err != nil {
		return nil, err
	}
	return &Apps{Home: dir, Command: command, App: realApp(dir), QuitWait: 15 * time.Second, Skill: skill.File}, nil
}

// ConfigPath is Claude Desktop's configuration file.
func (a *Apps) ConfigPath() string {
	return filepath.Join(a.Home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
}

// stampPath is touched on each change, to tell whether Claude started before it.
// The configuration's own time does not work: Claude rewrites that file itself.
func (a *Apps) stampPath() string {
	return filepath.Join(a.Home, ".config", "tentacles", "claude-desktop.changed")
}

type server struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// State is missing, bad, off, moved, restart or on.
func (a *Apps) State() string {
	if a.App.Installed() == "" {
		return "missing"
	}
	s, ok, err := a.entry()
	switch {
	case err != nil:
		return "bad"
	case !ok:
		return "off"
	}
	if _, err := exec.LookPath(s.Command); err != nil {
		return "moved"
	}
	if since, running := a.App.Running(); running {
		if fi, err := os.Stat(a.stampPath()); err == nil && since.Before(fi.ModTime()) {
			return "restart"
		}
	}
	return "on"
}

// Connect adds the tentacles server, or points it at this command.
func (a *Apps) Connect() error {
	return a.change(func(servers *object) error {
		var entry object
		if old, ok := servers.get(serverName); ok {
			// An entry that is not an object is replaced whole.
			entry, _ = parseObject(old)
		}
		entry.set("command", encode(a.Command))
		entry.set("args", encode([]string{"mcp"}))
		servers.set(serverName, entry.raw())
		return nil
	})
}

// Disconnect removes only the tentacles server.
func (a *Apps) Disconnect() error {
	return a.change(func(servers *object) error {
		servers.remove(serverName)
		return nil
	})
}

// Restart asks Claude Desktop to quit, waits and opens it again. It never
// forces it: an app that stays open may be holding something unsaved.
func (a *Apps) Restart() error {
	path := a.App.Installed()
	if path == "" {
		return errors.New("Claude Desktop is not installed")
	}
	if _, running := a.App.Running(); running {
		if err := a.App.Quit(); err != nil {
			return err
		}
		deadline := time.Now().Add(a.QuitWait)
		for running {
			if time.Now().After(deadline) {
				return errors.New("Claude Desktop did not quit")
			}
			time.Sleep(100 * time.Millisecond)
			_, running = a.App.Running()
		}
	}
	return a.App.Open(path)
}

// Test starts the configured server as Claude would and asks it for the Macs.
// It returns how many there are.
func (a *Apps) Test(ctx context.Context) (int, error) {
	s, ok, err := a.entry()
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("Claude Desktop is not connected")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Command, s.Args...)
	cmd.WaitDelay = time.Second
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "tentacles-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return 0, fmt.Errorf("the MCP server did not start: %w", err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_macs"})
	if err != nil {
		return 0, fmt.Errorf("list_macs: %w", err)
	}
	if res.IsError {
		return 0, errors.New("list_macs failed")
	}
	var out struct {
		Macs []any `json:"macs"`
	}
	b, err := json.Marshal(res.StructuredContent)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return len(out.Macs), err
}

// OtherConfig is what another MCP app needs, as text to paste.
func OtherConfig(command string) string {
	return "{\n  \"mcpServers\": {\n    \"" + serverName + "\": {\n      \"command\": " + string(encode(command)) +
		",\n      \"args\": [\"mcp\"]\n    }\n  }\n}"
}

// readSettled is os.ReadFile, but a blank file may be one caught while it is
// being saved in place: it counts as blank only if it stays so.
func readSettled(path string) ([]byte, error) {
	text, err := os.ReadFile(path)
	for try := 0; try < 3 && err == nil && len(bytes.TrimSpace(text)) == 0; try++ {
		time.Sleep(200 * time.Millisecond)
		text, err = os.ReadFile(path)
	}
	return text, err
}

// load reads the configuration. An absent or empty file counts as {}.
func (a *Apps) load() (text []byte, root, servers object, err error) {
	text, err = readSettled(a.ConfigPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil, nil
	}
	if err != nil || strings.TrimSpace(string(text)) == "" {
		return text, nil, nil, err
	}
	root, err = parseObject(text)
	if err == nil {
		if raw, ok := root.get("mcpServers"); ok && string(raw) != "null" {
			servers, err = parseObject(raw)
		}
	}
	if err != nil {
		return nil, nil, nil, ErrBadConfig
	}
	return text, root, servers, nil
}

func (a *Apps) entry() (server, bool, error) {
	var s server
	_, _, servers, err := a.load()
	if err != nil {
		return s, false, err
	}
	raw, ok := servers.get(serverName)
	if ok {
		// An entry of the wrong shape has no command, which reads as moved.
		_ = json.Unmarshal(raw, &s)
	}
	return s, ok, nil
}

// change edits mcpServers and writes the file only if its content differs.
// Claude writes the same file, so a change of its own starts us over.
func (a *Apps) change(edit func(servers *object) error) error {
	for try := range 5 {
		if try > 0 {
			time.Sleep(100 * time.Millisecond) // let the writer finish
		}
		if err := a.changeOnce(edit); !errors.Is(err, errChanged) {
			return err
		}
	}
	return ErrBusy
}

func (a *Apps) changeOnce(edit func(servers *object) error) error {
	old, root, servers, err := a.load()
	if err != nil {
		return err
	}
	had := servers.raw()
	if err := edit(&servers); err != nil {
		return err
	}
	if string(had) == string(servers.raw()) {
		return nil
	}
	root.set("mcpServers", servers.raw())
	next, err := root.indented()
	if err != nil {
		return err
	}
	if err := replaceFile(a.ConfigPath(), old, next); err != nil {
		return err
	}
	return touch(a.stampPath())
}

// replaceFile keeps a dated copy beside path, then writes next atomically with
// the same permissions. A symlink stays one: its target is what changes. It
// gives errChanged if the file is no longer old just before the rename.
func replaceFile(path string, old, next []byte) (err error) {
	target, err := resolve(path)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	fi, err := os.Stat(target)
	switch {
	case err == nil:
		mode = fi.Mode().Perm()
		if old != nil { // a blank file is copied too
			copied, err2 := backup(path, old, mode)
			if err2 != nil {
				return err2
			}
			// A copy of what was not replaced would only mislead.
			defer func() {
				if errors.Is(err, errChanged) {
					_ = os.Remove(copied)
				}
			}()
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return writeAtomic(target, next, mode, func() error {
		now, err := os.ReadFile(target)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if !bytes.Equal(now, old) {
			return errChanged
		}
		return nil
	})
}

// resolve follows the links of path, even to a file that does not exist yet.
func resolve(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return real, err
	}
	to, err := os.Readlink(path)
	if err != nil {
		return path, nil
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(path), to)
	}
	return to, nil
}

// backup returns the name of the copy it made.
func backup(path string, body []byte, mode fs.FileMode) (string, error) {
	base := strings.TrimSuffix(path, ".json") + ".backup-" + time.Now().Format("20060102-150405")
	name := base + ".json"
	for i := 2; ; i++ {
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) {
			name = fmt.Sprintf("%s-%d.json", base, i)
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(body)
		return name, errors.Join(err, f.Chmod(mode), f.Close())
	}
}

// writeAtomic renames a finished file over path, unless check, run last, says no.
func writeAtomic(path string, body []byte, mode fs.FileMode, check func() error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tentacles-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing left to remove after the rename
	_, err = f.Write(body)
	if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	return os.Rename(f.Name(), path)
}

func touch(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeAtomic(path, nil, 0o600, nil)
}
