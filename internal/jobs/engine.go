package jobs

// Containers, through a docker-compatible command that an installed extension
// supplies. Nothing here knows which software it is.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// jobLabel marks every job container with its project. Older versions list
	// by it, and start nothing while one runs.
	jobLabel = "tentacles.job"
	// queueLabel marks the containers of this queue, and its value names the
	// store: other versions use other labels, another store on the same Mac
	// another value, and nobody limits or deletes what is not theirs.
	queueLabel = "tentacles.queue"
)

// container is one that carries the job label, ours or an older version's.
type container struct {
	Name, Project, State string
	Ours                 bool
}

func (c container) up() bool { return c.State == "running" || c.State == "paused" }

// boxUse is what a running container takes now.
type boxUse struct{ Memory, Disk int64 }

// docker is the engine behind the command.
type docker struct {
	bin, mine string // the command, and this store's value of queueLabel
	// sizes are slow to ask for, so they are kept for a while.
	sizes  map[string]int64
	sizeAt time.Time
}

const (
	quick = 30 * time.Second
	// brief is for what the dispatcher does in its loop.
	brief = 10 * time.Second
)

func (d *docker) run(ctx context.Context, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var errOut strings.Builder
	c := exec.CommandContext(ctx, d.bin, args...)
	c.Stderr, c.WaitDelay = &errOut, 5*time.Second
	out, err := c.Output()
	if err != nil {
		if text := strings.TrimSpace(errOut.String()); text != "" {
			return "", errors.New(text)
		}
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func (d *docker) output(limit time.Duration, args ...string) (string, error) {
	return d.run(context.Background(), limit, args...)
}

// machine is the memory and the cores of where containers run. It fails while
// the software is down.
func (d *docker) machine() (memory int64, cpus int, err error) {
	out, err := d.output(quick, "info", "--format", "{{.MemTotal}} {{.NCPU}}")
	if err != nil {
		return 0, 0, err
	}
	if _, err := fmt.Sscan(out, &memory, &cpus); err != nil || memory == 0 {
		return 0, 0, errors.New("the container software did not answer")
	}
	return memory, cpus, nil
}

func (d *docker) containers() ([]container, error) {
	out, err := d.output(quick, "ps", "-a", "--filter", "label="+jobLabel, "--format",
		`{{.Names}}`+"\t"+`{{.Label "`+jobLabel+`"}}`+"\t"+`{{.State}}`+"\t"+`{{.Label "`+queueLabel+`"}}`)
	if err != nil {
		return nil, err
	}
	var all []container
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Split(l, "\t"); len(f) == 4 {
			all = append(all, container{Name: f[0], Project: f[1], State: f[2], Ours: f[3] == d.mine})
		}
	}
	return all, nil
}

// used is what every running container takes, also other people's.
func (d *docker) used() (map[string]boxUse, error) {
	out, err := d.output(quick, "stats", "--no-stream", "--format", "{{.Name}}\t{{.MemUsage}}")
	if err != nil {
		return nil, err
	}
	sizes := d.written()
	used := map[string]boxUse{}
	for _, l := range strings.Split(out, "\n") {
		if name, usage, ok := strings.Cut(l, "\t"); ok {
			now, _, _ := strings.Cut(usage, "/")
			used[name] = boxUse{Memory: parseSize(now), Disk: sizes[name]}
		}
	}
	return used, nil
}

// written is what each running container wrote outside its folders.
func (d *docker) written() map[string]int64 {
	if d.sizes != nil && time.Since(d.sizeAt) < time.Minute {
		return d.sizes
	}
	d.sizeAt = time.Now()
	out, err := d.output(quick, "ps", "-s", "--format", "{{.Names}}\t{{.Size}}")
	if err != nil {
		return d.sizes
	}
	d.sizes = map[string]int64{}
	for _, l := range strings.Split(out, "\n") {
		if name, size, ok := strings.Cut(l, "\t"); ok {
			now, _, _ := strings.Cut(size, "(") // "12MB (virtual 300MB)"
			d.sizes[name] = parseSize(now)
		}
	}
	return d.sizes
}

var units = []struct {
	name string
	size float64
}{{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"TiB", 1 << 40}, {"kB", 1e3}, {"KB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"B", 1}}

func parseSize(s string) int64 {
	s = strings.TrimSpace(s)
	for _, u := range units {
		if n, ok := strings.CutSuffix(s, u.name); ok {
			f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			if err != nil {
				return 0
			}
			return int64(f * u.size)
		}
	}
	return 0
}

func (d *docker) hasImage(image string) bool {
	_, err := d.output(quick, "image", "inspect", "--format", "{{.Id}}", image)
	return err == nil
}

func (d *docker) pull(ctx context.Context, image string) error {
	_, err := d.run(ctx, time.Hour, "pull", "-q", image)
	return err
}

// runArgs is a job as docker gets it: nothing but its folder, no privileges and
// no socket. Equal weights let any job use a core that another leaves idle; the
// memory limit is hard, and never swap.
func runArgs(j Job, folder, mine string) []string {
	limit := strconv.FormatInt(j.Cap, 10)
	args := []string{"run", "-d", "--name", j.Name, "--label", jobLabel + "=" + j.Project, "--label", queueLabel + "=" + mine,
		"--cpu-shares", "1024", "--memory", limit, "--memory-swap", limit,
		"-v", folder + ":/app", "-w", "/app", j.Image}
	return append(args, j.Command...)
}

func (d *docker) start(j Job, folder string) error {
	_, err := d.output(time.Hour, runArgs(j, folder, d.mine)...)
	return err
}

func (d *docker) limit(name string, memory int64) error {
	m := strconv.FormatInt(memory, 10)
	_, err := d.output(brief, "update", "--memory", m, "--memory-swap", m, name)
	return err
}

func (d *docker) pause(name string) error  { _, err := d.output(brief, "pause", name); return err }
func (d *docker) resume(name string) error { _, err := d.output(brief, "unpause", name); return err }
func (d *docker) kill(name string) error   { _, err := d.output(quick, "kill", name); return err }

// remove never forces: a running container stays.
func (d *docker) remove(name string) error { _, err := d.output(5*time.Minute, "rm", name); return err }

func (d *docker) prune() (string, error) { return d.output(10*time.Minute, "image", "prune", "-af") }

// ending is how a container is doing, or how it ended.
type ending struct {
	State string
	Exit  int
	OOM   bool
	Disk  int64
	Ours  bool // it bears this store's label
}

func (d *docker) inspect(name string) (ending, error) {
	out, err := d.output(5*time.Minute, "inspect", "--size", "--format",
		`{{.State.Status}}|{{.State.ExitCode}}|{{.State.OOMKilled}}|{{.SizeRw}}|{{index .Config.Labels "`+queueLabel+`"}}`, name)
	if err != nil {
		return ending{}, err
	}
	f := strings.Split(out, "|")
	if len(f) != 5 {
		return ending{}, fmt.Errorf("unexpected answer about a container: %q", out)
	}
	e := ending{State: f[0], OOM: f[2] == "true", Ours: f[4] == d.mine}
	e.Exit, _ = strconv.Atoi(f[1])
	e.Disk, _ = strconv.ParseInt(f[3], 10, 64)
	return e, nil
}

// state is inspect without the sizes, which are slow to add up.
func (d *docker) state(name string) (ending, error) {
	out, err := d.output(quick, "inspect", "--format",
		`{{.State.Status}}|{{index .Config.Labels "`+queueLabel+`"}}`, name)
	if err != nil {
		return ending{}, err
	}
	status, label, _ := strings.Cut(out, "|")
	return ending{State: status, Ours: label == d.mine}, nil
}

// logs writes what a container printed, from since when it is given. With
// follow it returns when the container ends.
func (d *docker) logs(ctx context.Context, name string, follow bool, since time.Time, out io.Writer) error {
	args := []string{"logs"}
	if follow {
		args = append(args, "-f")
	}
	if !since.IsZero() {
		args = append(args, "--since", since.UTC().Format(time.RFC3339Nano))
	}
	c := exec.CommandContext(ctx, d.bin, append(args, name)...)
	c.Stdout, c.Stderr, c.WaitDelay = out, out, 5*time.Second
	return c.Run()
}

// exists is true also when it cannot be told.
func (d *docker) exists(name string) bool {
	all, err := d.containers()
	if err != nil {
		return true
	}
	for _, c := range all {
		if c.Name == name {
			return true
		}
	}
	return false
}

// removed deletes a container, or finds that it is already gone.
func (d *docker) removed(name string) error {
	if err := d.remove(name); err != nil && d.exists(name) {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
