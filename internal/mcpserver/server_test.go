package mcpserver

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tentacles/internal/macs"
)

// connect starts the server with one Mac and an ssh that prints its script.
func connect(t *testing.T, ssh string) *mcp.ClientSession {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nfor last; do :; done\n"+ssh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	l := &macs.List{}
	path := filepath.Join(t.TempDir(), "macs.json")
	l, err := macs.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Add("office", "u@h"); err != nil {
		t.Fatal(err)
	}
	a, b := mcp.NewInMemoryTransports()
	if _, err := New("test", func() (*macs.List, error) { return l, nil }).Connect(t.Context(), a, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func use(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	r, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error(), true
	}
	return r.Content[0].(*mcp.TextContent).Text, r.IsError
}

func TestToolsLeaveOutProtection(t *testing.T) {
	cs := connect(t, "")
	r, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range r.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	want := "ask_claude cancel_job check_mac job_logs list_jobs list_macs pull_result run_job"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestCalls(t *testing.T) {
	cs := connect(t, `printf '%s' "$last"`)
	if s, bad := use(t, cs, "job_logs", map[string]any{"job": "a-1"}); bad || !strings.HasSuffix(s, "job logs '--tail=200' '--follow=false' '--' 'a-1'") {
		t.Fatal(s)
	}
	if s, bad := use(t, cs, "ask_claude", map[string]any{"prompt": "--dangerously-skip-permissions"}); bad || !strings.HasSuffix(s, "'--' '--dangerously-skip-permissions'") {
		t.Fatal(s)
	}
	for name, args := range map[string]map[string]any{
		"list_jobs":   {"mac": "missing"},
		"pull_result": {"project_dir": t.TempDir(), "path": "../x"},
		"run_job":     {"project_dir": "/", "command": []string{"b"}},
	} {
		if s, bad := use(t, cs, name, args); !bad {
			t.Errorf("%s accepted %v: %s", name, args, s)
		}
	}
}

func TestFailureKeepsOutput(t *testing.T) {
	cs := connect(t, "echo reason >&2; exit 3")
	if s, bad := use(t, cs, "list_jobs", nil); !bad || !strings.Contains(s, "reason") || !strings.Contains(s, "exit code 3") {
		t.Fatal(s, bad)
	}
}

// A check starts job software, so it does not pass as read-only.
func TestCheckMacSaysItStartsThings(t *testing.T) {
	r, err := connect(t, "").ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*mcp.Tool{}
	for _, tool := range r.Tools {
		tools[tool.Name] = tool
	}
	c := tools["check_mac"]
	if a := c.Annotations; a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint || !a.IdempotentHint {
		t.Errorf("annotations: %+v", a)
	}
	if !strings.Contains(c.Description, "starts") || !strings.Contains(c.Description, "cut") {
		t.Error(c.Description)
	}
	if d := tools["list_jobs"].Description; !strings.Contains(d, "container") || !strings.Contains(d, "check_mac") {
		t.Error(d)
	}
}

func TestRunJobWithAnImage(t *testing.T) {
	t.Setenv("TENTACLES_HOME", t.TempDir())
	cs := connect(t, `case "$last" in
*"job reserve '--image=node:22' '--containers=orbstack'"*) echo '{"name":"a-1","folder":".tentacles/projects/a"}' ;;
*"job queue '--keep' '--' 'a-1'"*) echo '{"name":"a-1","state":"running"}' ;;
*) echo "unexpected $last" >&2; exit 1 ;;
esac`)
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "rsync"), []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	s, bad := use(t, cs, "run_job", map[string]any{"project_dir": t.TempDir(), "command": []string{"make"}, "image": "node:22", "keep": true})
	if bad || !strings.Contains(s, "a-1") || !strings.Contains(s, "only /app stays") {
		t.Fatal(s, bad)
	}
}

// A job that does not fit waits its turn, and the model is told why.
func TestRunAndPullOfSeveralJobs(t *testing.T) {
	t.Setenv("TENTACLES_HOME", t.TempDir())
	cs := connect(t, `case "$last" in
*"job reserve"*) echo '{"name":"a-1","folder":".tentacles/projects/a"}' ;;
*"job queue '--memory=3'"*) echo '{"name":"a-1","state":"waiting","why":"needs 3.0 GB of memory, 1.0 GB are free"}' ;;
*"job folder '--job=a-1'"*) echo '{"job":"a-1","folder":".tentacles/projects/a"}' ;;
*) echo "unexpected $last" >&2; exit 1 ;;
esac`)
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "rsync"), []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	dir := t.TempDir()
	if s, bad := use(t, cs, "run_job", map[string]any{"project_dir": dir, "command": []string{"make"}, "memory_gb": 3}); bad ||
		!strings.Contains(s, "a-1") || !strings.Contains(s, "waiting: needs 3.0 GB of memory") {
		t.Fatal(s, bad)
	}
	if s, bad := use(t, cs, "pull_result", map[string]any{"project_dir": dir, "path": "dist", "job": "a-1"}); bad {
		t.Fatal(s)
	}
}
