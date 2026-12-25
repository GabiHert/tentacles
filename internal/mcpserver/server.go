// Package mcpserver offers the job commands as MCP tools over stdio.
//
// Commands that change who is protected (on, off) or what is installed
// (setup, extend, deploy, clean) are left out on purpose: only a person runs those.
package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tentacles/internal/macs"
	"tentacles/internal/remote"
)

const (
	defaultTail = 200
	maxOutput   = 50_000 // bytes, to spare the model's context
)

const instructions = `Runs heavy jobs on Macs lent by other people. A Mac takes jobs only in mode "working" (lid closed, on charger). It runs as many jobs at once as fit; the others wait in line and start by themselves, so do not send one again because it waits. "stopped" means someone is using it, and running jobs were killed on purpose: tell the user instead of retrying. "maintenance" takes jobs, but the owner's protection is paused. "no answer" means asleep, off the network or waiting for a password after a restart. Never send secrets, and ask before sending code that looks like it belongs to the user's employer.`

type Mac struct {
	Mac string `json:"mac,omitempty" jsonschema:"alias of the Mac; empty for the default one"`
}

type runInput struct {
	Mac
	ProjectDir string   `json:"project_dir" jsonschema:"absolute path of the local project folder to copy"`
	Command    []string `json:"command" jsonschema:"command and arguments, run in the project folder without a shell; for shell syntax use [\"sh\",\"-c\",\"...\"]"`
	MemoryGB   float64  `json:"memory_gb,omitempty" jsonschema:"how much memory the job needs, in GB; leave out to let the Mac learn it"`
	Image      string   `json:"image,omitempty" jsonschema:"container image to run the command in, such as node:22; leave out to run directly on macOS. The Mac needs an extension that runs containers"`
	Keep       bool     `json:"keep,omitempty" jsonschema:"keep the container after the job ends, until a person cleans the jobs; only with image"`
}

type logsInput struct {
	Mac
	Job  string `json:"job,omitempty" jsonschema:"job name; empty for the latest job"`
	Tail int    `json:"tail,omitempty" jsonschema:"how many of the last lines to return; 200 if empty"`
}

type cancelInput struct {
	Mac
	Job string `json:"job" jsonschema:"job name"`
}

type pullInput struct {
	Mac
	ProjectDir string `json:"project_dir" jsonschema:"absolute path of the same local project folder used in run_job"`
	Path       string `json:"path" jsonschema:"file or folder inside the project, such as dist"`
	Job        string `json:"job,omitempty" jsonschema:"the job that made it; empty for the project's latest"`
}

type claudeInput struct {
	Mac
	Prompt string `json:"prompt" jsonschema:"what to check on that Mac"`
}

type listOutput struct {
	Macs []macs.Status `json:"macs"`
}

// Loader reads the list on every call, so new Macs show up without a restart.
type Loader func() (*macs.List, error)

func New(version string, load Loader) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "tentacles", Version: version},
		&mcp.ServerOptions{Instructions: instructions})
	yes, no := true, false
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &no}

	mcp.AddTool(s, &mcp.Tool{Name: "list_macs", Annotations: readOnly,
		Description: "List the borrowed Macs, which one is the default and the mode of each."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listOutput, error) {
			l, err := load()
			if err != nil {
				return nil, listOutput{}, err
			}
			return nil, listOutput{l.Status(ctx)}, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "run_job", Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &yes},
		Description: "Copy a local project folder to a Mac and start a command there: directly on macOS, or with image in a container, where the folder is /app and only what is written there stays. Returns the job name at once, and \"waiting: why\" when it has to wait its turn; follow it with list_jobs and job_logs. Git data, .env files, node_modules and ignored files are not copied. A second job of a project, or one that waits, works in its own copy of the folder. Only change files inside the project folder unless the user asks otherwise."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in runInput) (*mcp.CallToolResult, any, error) {
			if len(in.Command) == 0 {
				return nil, nil, errors.New("command is required")
			}
			return call(load, in.Mac, in.ProjectDir, func(r remote.Client) error {
				r.Memory = max(in.MemoryGB, 0)
				r.Image, r.Keep = in.Image, in.Keep
				return r.Run(ctx, in.Command)
			})
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_jobs", Annotations: readOnly,
		Description: "List jobs and their state. killed or interrupted usually means that someone opened the lid or unplugged the Mac. That also stops the software that runs containers: if a job then fails with container errors, check_mac starts it again."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in Mac) (*mcp.CallToolResult, any, error) {
			return call(load, in, "", func(r remote.Client) error { return r.Jobs(ctx) })
		})

	mcp.AddTool(s, &mcp.Tool{Name: "job_logs", Annotations: readOnly,
		Description: "Return the last lines a job printed."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in logsInput) (*mcp.CallToolResult, any, error) {
			if in.Tail <= 0 {
				in.Tail = defaultTail
			}
			return call(load, in.Mac, "", func(r remote.Client) error { return r.Logs(ctx, in.Job, in.Tail, false) })
		})

	mcp.AddTool(s, &mcp.Tool{Name: "cancel_job", Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
		Description: "Kill a running job, or take a waiting one out of the line. Its output is kept. Only when the user asks."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in cancelInput) (*mcp.CallToolResult, any, error) {
			return call(load, in.Mac, "", func(r remote.Client) error { return r.Cancel(ctx, in.Job) })
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pull_result", Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
		Description: "Bring a file or folder a job produced back into the local project folder, overwriting files of the same name."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in pullInput) (*mcp.CallToolResult, any, error) {
			return call(load, in.Mac, in.ProjectDir, func(r remote.Client) error {
				r.Job = in.Job
				return r.Pull(ctx, in.Path)
			})
		})

	// Not read-only: a check may start what it checks, and pull a test image.
	mcp.AddTool(s, &mcp.Tool{Name: "check_mac", Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true, OpenWorldHint: &yes},
		Description: "Check that the software added to a Mac works. It also starts job software that is not running, such as a container engine after a cut stopped it. Prints nothing if none was added. If something is missing, tell the user: only they can install it, with tentacles extend."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in Mac) (*mcp.CallToolResult, any, error) {
			return call(load, in, "", func(r remote.Client) error { return r.Check(ctx) })
		})

	mcp.AddTool(s, &mcp.Tool{Name: "ask_claude", Annotations: &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &yes},
		Description: "Ask the Claude Code on that Mac to check something, such as what is using disk space. It cannot do anything that needs approval. Returns JSON with the answer in result."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in claudeInput) (*mcp.CallToolResult, any, error) {
			if strings.TrimSpace(in.Prompt) == "" {
				return nil, nil, errors.New("prompt is required")
			}
			// "--" keeps a prompt from being read as an option.
			return call(load, in.Mac, "", func(r remote.Client) error { return r.Claude(ctx, []string{"--", in.Prompt}) })
		})
	return s
}

// Run serves until the client disconnects.
func Run(ctx context.Context, version string, load Loader) error {
	return New(version, load).Run(ctx, &mcp.StdioTransport{})
}

// call runs f on the chosen Mac and returns what it printed.
func call(load Loader, mac Mac, dir string, f func(remote.Client) error) (*mcp.CallToolResult, any, error) {
	l, err := load()
	if err != nil {
		return nil, nil, err
	}
	h, err := l.Get(mac.Mac)
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	err = f(remote.Client{Host: h, Dir: dir, Out: &out, Err: &out})
	text := strings.TrimSpace(clip(out.String()))
	if err != nil {
		return nil, nil, errors.New(strings.TrimSpace(err.Error() + "\n" + text))
	}
	if text == "" {
		text = "ok"
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

// clip keeps the end, where errors usually are.
func clip(s string) string {
	if len(s) <= maxOutput {
		return s
	}
	cut := len(s) - maxOutput
	return fmt.Sprintf("[%d bytes omitted]\n", cut) + strings.ToValidUTF8(s[cut:], "")
}
