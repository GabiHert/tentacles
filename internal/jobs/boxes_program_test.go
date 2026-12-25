//go:build darwin

package jobs

// Container jobs through the whole program, with a fake docker that runs
// commands of this Mac, supplied by a fake extension.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type fakeBox struct {
	Name, Project, Image, Folder string
	Pid                          int
	Cap                          string
	Ours                         string // the value of the queue's label
	Paused                       bool
}

// fakeDocker keeps each container in a file beside itself. "mem:500" says that
// it uses 500 MiB; an image named "absent…" or "slow" has to be pulled, and
// "bad" cannot be. While the file "down" exists, nothing answers.
func fakeDocker(dir string, args []string) {
	fail := func(v ...any) { fmt.Fprintln(os.Stderr, v...); os.Exit(1) }
	exists := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	touch := func(name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	path := func(name, ext string) string { return filepath.Join(dir, "containers", name+ext) }
	load := func(name string) (b fakeBox) {
		raw, err := os.ReadFile(path(name, ".json"))
		if err != nil {
			fail("No such container:", name)
		}
		json.Unmarshal(raw, &b)
		return b
	}
	save := func(b fakeBox) {
		raw, _ := json.Marshal(b)
		os.WriteFile(path(b.Name, ".tmp"), raw, 0o644)
		os.Rename(path(b.Name, ".tmp"), path(b.Name, ".json"))
	}
	state := func(b fakeBox) (string, int) {
		if raw, err := os.ReadFile(path(b.Name, ".exit")); err == nil {
			n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
			return "exited", n
		}
		if syscall.Kill(b.Pid, 0) != nil {
			return "exited", 255
		}
		if b.Paused {
			return "paused", 0
		}
		return "running", 0
	}
	all := func() (out []fakeBox) {
		files, _ := filepath.Glob(path("*", ".json"))
		for _, f := range files {
			out = append(out, load(strings.TrimSuffix(filepath.Base(f), ".json")))
		}
		return out
	}
	if exists("down") {
		fail("Cannot connect to the Docker daemon")
	}
	if exists("hang") {
		time.Sleep(30 * time.Second)
		fail("hung")
	}
	if args[0] == "stats" && exists("no-stats") || args[0] == "logs" && exists("no-logs") {
		fail("error from daemon")
	}
	name := args[len(args)-1]
	os.MkdirAll(filepath.Join(dir, "containers"), 0o755)
	switch args[0] {
	case "info":
		fmt.Println(int64(4096<<20), 8)
	case "ps":
		for _, b := range all() {
			s, _ := state(b)
			if args[1] == "-s" {
				fmt.Printf("%s\t10MB (virtual 1GB)\n", b.Name)
				continue
			}
			fmt.Printf("%s\t%s\t%s\t%s\n", b.Name, b.Project, s, b.Ours)
		}
	case "stats":
		if exists("slow-stats") { // longer than a tick waits
			time.Sleep(4 * time.Second)
		}
		for _, b := range all() {
			if s, _ := state(b); s != "exited" {
				m, _ := strings.CutPrefix(b.Image, "mem:")
				if _, err := strconv.Atoi(m); err != nil {
					m = "10"
				}
				fmt.Printf("%s\t%sMiB / 3GiB\n", b.Name, m)
			}
		}
	case "image":
		switch {
		case args[1] == "prune":
			if exists("slow-image") {
				time.Sleep(3 * time.Second)
			}
			touch("pruned", "")
			fmt.Println("Total reclaimed space: 0B")
		case (strings.HasPrefix(name, "absent") || name == "slow") && !exists("images/"+name), name == "bad":
			fail("No such image:", name)
		}
	case "pull":
		if name == "bad" {
			fail("pull access denied for bad")
		}
		for n := 0; name == "slow" && !exists("downloaded") && n < 400; n++ {
			if exists("down") {
				fail("connection lost")
			}
			time.Sleep(50 * time.Millisecond)
		}
		touch("images/"+name, "")
	case "run":
		if exists("slow-run") {
			touch("in-run", "")
		}
		for n := 0; exists("slow-run") && n < 2400; n++ {
			time.Sleep(50 * time.Millisecond)
		}
		var b fakeBox
		i := 1
		for ; strings.HasPrefix(args[i], "-"); i++ {
			if args[i] == "-d" {
				continue
			}
			v := args[i+1]
			switch args[i] {
			case "--name":
				b.Name = v
			case "--memory":
				b.Cap = v
			case "--label":
				if p, ok := strings.CutPrefix(v, jobLabel+"="); ok {
					b.Project = p
				}
				if value, ok := strings.CutPrefix(v, queueLabel+"="); ok {
					b.Ours = value
				}
			case "-v":
				b.Folder = strings.TrimSuffix(v, ":/app")
			}
			i++
		}
		b.Image = args[i]
		if _, err := os.Stat(path(b.Name, ".json")); err == nil {
			fail("Conflict. The container name is already in use")
		}
		out, _ := os.Create(path(b.Name, ".out"))
		c := exec.Command("/bin/sh", append([]string{"-c", `"$@"; echo $? > "$0.tmp"; mv "$0.tmp" "$0"`, path(b.Name, ".exit")}, args[i+1:]...)...)
		c.Dir, c.Stdout, c.Stderr, c.SysProcAttr = b.Folder, out, out, &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			fail(err)
		}
		b.Pid = c.Process.Pid
		save(b)
		fmt.Println("0123456789ab")
	case "update":
		load(name)
		touch("limits/"+name, args[2])
	case "pause", "unpause":
		b := load(name)
		b.Paused = args[0] == "pause"
		syscall.Kill(-b.Pid, map[bool]syscall.Signal{true: syscall.SIGSTOP, false: syscall.SIGCONT}[b.Paused])
		save(b)
	case "kill":
		b := load(name)
		if s, _ := state(b); s == "exited" {
			fail("is not running")
		}
		syscall.Kill(-b.Pid, syscall.SIGKILL)
		os.WriteFile(path(name, ".exit"), []byte("137"), 0o644)
	case "rm":
		if exists("slow-rm") {
			time.Sleep(3 * time.Second)
		}
		if exists("stuck") {
			fail("device busy")
		}
		if s, _ := state(load(name)); s != "exited" {
			fail("container is running")
		}
		// What the job's file says as its container goes.
		raw, _ := os.ReadFile(filepath.Join(dir, "t", "jobs", name, "job.json"))
		touch("at-rm/"+name, string(raw))
		for _, ext := range []string{".json", ".exit", ".out"} {
			os.Remove(path(name, ext))
		}
	case "inspect":
		b := load(name)
		s, code := state(b)
		if !strings.Contains(strings.Join(args, " "), "SizeRw") {
			fmt.Printf("%s|%s\n", s, b.Ours)
			return
		} else if exists("no-size") {
			fail("sizes take too long")
		}
		fmt.Printf("%s|%d|%t|1000|%s\n", s, code, exists("oom"), b.Ours)
	case "logs":
		b := load(name)
		follow, since := false, false
		for _, a := range args[1:] {
			follow, since = follow || a == "-f", since || a == "--since"
		}
		f, err := os.Open(path(name, ".out"))
		if err != nil {
			fail(err)
		}
		if since {
			f.Seek(0, 2)
		}
		buf := make([]byte, 4096)
		for {
			s, _ := state(b) // asked first, so the last lines are never missed
			for {
				n, _ := f.Read(buf)
				if n == 0 {
					break
				}
				os.Stdout.Write(buf[:n])
			}
			if !follow || s == "exited" {
				return
			}
			if exists("down") {
				fail("connection lost")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// containers installs a fake extension that supplies the fake docker.
func (h rig) containers() rig {
	h.t.Helper()
	self, err := os.Executable()
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(h.dir, "docker")); err != nil {
		h.t.Fatal(err)
	}
	h.extension("fake", fmt.Sprintf(`# title: Acme Boxes
containers() { echo '%[1]s/docker'; }
check() { echo x >> '%[1]s/checks'; [ -e '%[1]s/broken' ] && return 1; rm -f '%[1]s/down'; }
install() { :; }
`, h.dir))
	return h
}

func (h rig) extension(name, script string) {
	h.t.Helper()
	dir := h.extensionsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".sh"), []byte(script), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h rig) reserveBox(project, image string, files map[string]string) Job {
	h.t.Helper()
	j, err := h.ReserveImage(project, image, 0, []string{"orbstack"})
	if err != nil {
		h.t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(h.Path(j), name), []byte(text), 0o644); err != nil {
			h.t.Fatal(err)
		}
	}
	return j
}

func (h rig) queueBox(j Job, script string, memory float64, o ...Options) Job {
	h.t.Helper()
	got, err := h.Queue(j.Name, []string{"sh", "-c", script}, int64(memory*gb), o...)
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h rig) sendBox(project, image, script string, memory float64, o ...Options) Job {
	h.t.Helper()
	return h.queueBox(h.reserveBox(project, image, nil), script, memory, o...)
}

func (h rig) has(container string) bool {
	_, err := os.Stat(filepath.Join(h.dir, "containers", container+".json"))
	return err == nil
}

func (h rig) box(name string) (b fakeBox) {
	h.t.Helper()
	raw, err := os.ReadFile(filepath.Join(h.dir, "containers", name+".json"))
	if err != nil {
		h.t.Fatal(err)
	}
	json.Unmarshal(raw, &b)
	return b
}

// killBoxes ends every container, as the death of the software does.
func (h rig) killBoxes() {
	files, _ := filepath.Glob(filepath.Join(h.dir, "containers", "*.json"))
	for _, f := range files {
		b := h.box(strings.TrimSuffix(filepath.Base(f), ".json"))
		if _, err := os.Stat(strings.TrimSuffix(f, ".json") + ".exit"); err != nil && b.Pid > 1 {
			syscall.Kill(-b.Pid, syscall.SIGKILL)
		}
	}
}

func (h rig) raw(name string) Job {
	h.t.Helper()
	j, err := h.load(name)
	if err != nil {
		h.t.Fatal(err)
	}
	return j
}

func (h rig) succeeded(name string) {
	h.t.Helper()
	if j := h.ended(name); j.Result != "succeeded" {
		h.t.Fatalf("%s: %s: %s", name, j.Result, h.output(name))
	}
}

func (h rig) checks() int {
	b, _ := os.ReadFile(filepath.Join(h.dir, "checks"))
	return bytes.Count(b, []byte("x"))
}

func TestOnlyOneHeavyContainerAtATime(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:1500", h.hold("a"), 2.2)
	b := h.sendBox("b", "mem:100", "echo b", 2.2)
	if a.State != stateStarting && a.State != stateRunning || b.State != stateWaiting || !strings.Contains(b.Why, "memory") {
		t.Fatalf("%+v\n%+v", a, b)
	}
	h.release("a")
	h.succeeded(a.Name)
	h.succeeded(b.Name)
	if got := h.output(b.Name); got != "b\n" {
		t.Fatalf("%q", got)
	}
}

func TestSeveralContainersAtOnce(t *testing.T) {
	h := newRig(t).containers()
	var jobs []Job
	for i := range 4 {
		jobs = append(jobs, h.sendBox(fmt.Sprintf("p%d", i), "mem:50", h.hold("all"), 0.1))
	}
	h.until("all run", func() bool {
		return h.has(jobs[0].Name) && h.has(jobs[1].Name) && h.has(jobs[2].Name) && h.has(jobs[3].Name)
	})
	if err := h.Cancel(jobs[1].Name, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := h.ended(jobs[1].Name).Result; got != "cancelled" {
		t.Fatal(got)
	}
	if got := h.job(jobs[0].Name); got.Result != "running" {
		t.Fatal(got.Result)
	}
	h.release("all")
	for _, i := range []int{0, 2, 3} {
		h.succeeded(jobs[i].Name)
	}
}

func TestContainerJobsOfOneProjectKeepTheirFiles(t *testing.T) {
	h := newRig(t).containers()
	a := h.queueBox(h.reserveBox("p", "mem:50", map[string]string{"in": "one"}), h.hold("p")+"; cp in out", 0.1)
	b := h.queueBox(h.reserveBox("p", "mem:50", map[string]string{"in": "two"}), h.hold("p")+"; cp in out", 0.1)
	if a.Copy || !b.Copy || a.Name == b.Name {
		t.Fatalf("%+v %+v", a, b)
	}
	h.release("p")
	for j, want := range map[*Job]string{&a: "one", &b: "two"} {
		h.succeeded(j.Name)
		folder, _, _, err := h.Folder("p", j.Name)
		if out, _ := os.ReadFile(filepath.Join(h.Dir, folder, "out")); err != nil || string(out) != want {
			t.Errorf("%s: %q, want %q: %v", j.Name, out, want, err)
		}
	}
}

func TestAfterTheEndOfAContainer(t *testing.T) {
	h := newRig(t).containers()
	good := h.sendBox("a", "mem:10", "echo 1; echo 2; echo bad >&2", 0.1)
	kept := h.sendBox("b", "mem:10", "true", 0.1, Options{Keep: true})
	failed := h.sendBox("c", "mem:10", "echo why; exit 3", 0.1)
	h.succeeded(good.Name)
	h.succeeded(kept.Name)
	if got := h.ended(failed.Name).Result; got != "failed (exit code 3)" {
		t.Fatal(got)
	}
	h.until("the good one's container goes", func() bool { return !h.has(good.Name) })
	if !h.has(kept.Name) || !h.has(failed.Name) {
		t.Error("containers:", h.has(good.Name), h.has(kept.Name), h.has(failed.Name))
	}
	if got := h.output(good.Name); got != "1\n2\nbad\n" {
		t.Errorf("%q", got)
	}
	var list bytes.Buffer
	if err := h.Print(&list); err != nil || !strings.Contains(list.String(), "IMAGE") || !strings.Contains(list.String(), "mem:10") {
		t.Error(list.String(), err)
	}
	// Space is wanted: the failed one's goes, and its output stays.
	h.write("disk", "900000000")
	h.send("d", "true", 0.1)
	h.until("the failed one's container goes", func() bool { return !h.has(failed.Name) })
	if got := h.output(failed.Name); got != "why\n" || !h.has(kept.Name) {
		t.Errorf("%q", got)
	}
}

func TestOutOfMemoryIsSaid(t *testing.T) {
	h := newRig(t).containers()
	h.write("oom", "")
	j := h.sendBox("p", "mem:10", "exit 137", 0.1)
	if got := h.ended(j.Name); got.status() != "failed (exit code 137), out of memory" {
		t.Fatal(got.status())
	}
}

func TestABadImageIsAnErrorOfRun(t *testing.T) {
	h := newRig(t).containers()
	j := h.reserveBox("a", "bad", nil)
	_, err := h.Queue(j.Name, []string{"true"}, 0, Options{Wait: true})
	if err == nil || !strings.Contains(err.Error(), "could not start: pull access denied") {
		t.Fatal(err)
	}
	if got := h.ended(j.Name); !strings.HasPrefix(got.Result, "failed: pull access denied") || !strings.Contains(h.output(j.Name), "pull access") {
		t.Fatal(got.Result)
	}
	// One that is missing is pulled.
	k := h.sendBox("a", "absent:1", "echo pulled", 0.1, Options{Wait: true})
	h.succeeded(k.Name)
}

func TestCancelWhileTheImageDownloads(t *testing.T) {
	h := newRig(t).containers()
	j := h.sendBox("a", "slow", "echo never", 0.1)
	h.until("it downloads", func() bool { return h.job(j.Name).status() == "starting: downloading the image" })
	began := time.Now()
	if err := h.Cancel(j.Name, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := h.ended(j.Name).Result; got != "cancelled" || h.has(j.Name) || time.Since(began) > 10*time.Second {
		t.Fatal(got, h.has(j.Name), time.Since(began))
	}
}

func TestPausedContainersGoOn(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:50", h.hold("a"), 0.1)
	b := h.sendBox("b", "mem:50", h.hold("b"), 0.1)
	h.until("both run", func() bool { return h.has(a.Name) && h.has(b.Name) })
	h.write("disk", "500000000")
	h.until("the newest pauses", func() bool { return h.job(b.Name).Paused && h.box(b.Name).Paused })
	if h.job(a.Name).Paused {
		t.Error("both paused")
	}
	if why := h.job(b.Name).Why; why != noDiskWhy {
		t.Error(why)
	}
	// The disk stays full, and it goes on all the same once it is alone.
	h.release("a")
	h.release("b")
	h.succeeded(a.Name)
	h.succeeded(b.Name)
}

// A cut: the guard kills the software, its containers and the command that
// follows them, and spares the supervisors and the dispatcher.
func TestTheGuardCutsContainersWithBothKindsWaiting(t *testing.T) {
	h := newRig(t).containers()
	h.write("memory", strconv.Itoa(6<<30))
	a := h.sendBox("a", "mem:1500", "sleep 600", 2.2)
	b := h.queueBox(h.reserveBox("b", "mem:100", map[string]string{"in": "kept"}), "cat in", 2.2)
	c := h.send("c", "echo plain", 4) // beside what the container was promised
	h.until("the first runs", func() bool { return h.has(a.Name) })
	if b.State != stateWaiting || c.State != stateWaiting {
		t.Fatal(b.State, c.State)
	}
	h.write("open", "")
	h.write("down", "")
	h.killBoxes()
	if got := h.ended(a.Name).Result; got != "interrupted" {
		t.Fatal(got)
	}
	time.Sleep(time.Second)
	if h.job(b.Name).Result != "waiting" || h.job(c.Name).Result != "waiting" || h.checks() != 0 {
		t.Fatal(h.job(b.Name).Result, h.job(c.Name).Result, h.checks())
	}
	if _, err := h.Queue(h.reserveBox("d", "mem:1", nil).Name, []string{"true"}, 0); err != nil || h.checks() != 0 {
		t.Fatal("started the software with the lid open", err, h.checks())
	}
	h.remove("open")
	h.succeeded(b.Name)
	h.succeeded(c.Name)
	if h.output(b.Name) != "kept" || h.checks() != 1 {
		t.Fatal(h.output(b.Name), h.checks())
	}
}

// After a restart everything is gone: the supervisors and the dispatcher too.
func TestARestartWithContainers(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:1500", "echo began; sleep 600", 2.2)
	b := h.sendBox("b", "mem:100", "echo b", 2.2)
	h.until("the first runs", func() bool { return h.has(a.Name) && h.output(a.Name) != "" })
	h.write("open", "")
	syscall.Kill(h.dispatcher(), syscall.SIGKILL)
	h.killSupervisors()
	h.killCommands() // or a "logs" left behind says the connection dropped
	h.write("down", "")
	h.killBoxes()
	h.remove("open")
	if err := h.Revive(); err != nil {
		t.Fatal(err)
	}
	h.succeeded(b.Name)
	if got := h.ended(a.Name).Result; got != "interrupted" || h.output(a.Name) != "began\n" {
		t.Fatal(got, h.output(a.Name))
	}
}

// killSupervisors kills every supervisor of this test: the processes run as
// "supervise <this test's folder> <job>".
func (h rig) killSupervisors() {
	h.t.Helper()
	procs, err := ThisMac{}.Processes()
	if err != nil {
		h.t.Fatal(err)
	}
	for _, p := range procs {
		b, _ := unix.SysctlRaw("kern.procargs2", p.PID)
		if bytes.Contains(b, []byte("\x00supervise\x00"+h.dir+"\x00")) {
			syscall.Kill(p.PID, syscall.SIGKILL)
		}
	}
}

// A supervisor that dies alone leaves a container nobody follows: it is killed,
// and the job is never run again.
func TestAContainerNobodyFollowsIsKilled(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:10", "echo began; sleep 600", 0.1)
	h.until("it runs", func() bool { return h.has(a.Name) && h.output(a.Name) != "" })
	pid := h.box(a.Name).Pid
	h.killSupervisors()
	h.until("it is written down", func() bool { return h.raw(a.Name).State == stateEnded })
	h.until("the container is killed", func() bool { s := processState(pid); return s == "" || s == "Z" })
	// Like any job that did not succeed, it keeps its container for a while.
	h.until("the dispatcher leaves", func() bool { return h.dispatcher() == 0 })
	if !h.has(a.Name) {
		t.Fatal("removed the container of a job nobody saw end")
	}
	if h.job(a.Name).Result != "interrupted" || h.output(a.Name) != "began\n" {
		t.Fatal(h.job(a.Name).Result, h.output(a.Name))
	}
	h.write("disk", "900000000")
	h.send("d", "true", 0.1)
	h.until("until disk is wanted", func() bool { return !h.has(a.Name) })
	if h.output(a.Name) != "began\n" {
		t.Fatal(h.output(a.Name))
	}
}

func TestSoftwareThatStaysDown(t *testing.T) {
	h := newRig(t).containers()
	h.write("down", "")
	h.write("broken", "")
	box := h.sendBox("a", "mem:10", "echo box", 0.1)
	if box.State != stateWaiting || box.Why != "waiting for Acme Boxes to answer" {
		t.Fatalf("%+v", box)
	}
	// Plain jobs go on beside it.
	h.succeeded(h.send("b", "true", 0.1).Name)
	time.Sleep(time.Second)
	// Once at reserve: the dispatcher waits its two minutes from there.
	if got := h.checks(); got != 1 {
		t.Fatal("checks:", got)
	}
	h.remove("down")
	h.succeeded(box.Name)
}

func TestPlainJobsNeverStartTheSoftware(t *testing.T) {
	h := newRig(t).containers()
	h.write("down", "")
	h.succeeded(h.send("p", "true", 0.1).Name)
	if h.checks() != 0 {
		t.Fatal("checks:", h.checks())
	}
}

func TestAContainerOfAnOlderVersion(t *testing.T) {
	h := newRig(t).containers()
	base := filepath.Join(h.Dir, "projects", "p")
	os.MkdirAll(base, 0o700)
	old := exec.Command(filepath.Join(h.dir, "docker"), "run", "-d", "--name", "p-0101-000000", "--label", jobLabel+"=p", "--label", "tentacles.box=1", "-v", base+":/app", "-w", "/app", "mem:2900", "sh", "-c", h.hold("old"))
	if out, err := old.CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	// Its folder is in use, its memory is counted, and it is left alone.
	j := h.sendBox("p", "mem:100", "true", 1)
	if !j.Copy || j.State != stateWaiting {
		t.Fatalf("%+v", j)
	}
	var said bytes.Buffer
	h.Err = &said
	if _, err := h.Clean(true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said.String(), "1 container(s) of an older version were left alone") {
		t.Error(said.String())
	}
	h.release("old")
	h.succeeded(j.Name)
	if !h.has("p-0101-000000") {
		t.Error("deleted a container of an older version")
	}
}

func TestANameOfAnOlderContainer(t *testing.T) {
	h := newRig(t).containers()
	now := time.Now()
	for _, at := range []time.Time{now, now.Add(time.Second), now.Add(2 * time.Second)} {
		name := "p-" + at.Format("0102-150405")
		c := exec.Command(filepath.Join(h.dir, "docker"), "run", "-d", "--name", name, "--label", jobLabel+"=p", "-v", h.dir+":/app", "mem:1", "true")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	if j := h.reserveBox("p", "mem:1", nil); h.has(j.Name) {
		t.Fatal("took the name of a container: ", j.Name)
	}
}

func TestCleanContainerJobs(t *testing.T) {
	h := newRig(t).containers()
	done := h.sendBox("d", "mem:10", "echo why; exit 1", 0.1)
	h.ended(done.Name)
	a := h.sendBox("a", "mem:1500", h.hold("a"), 2.2)
	b := h.sendBox("b", "mem:10", "echo b", 2.2)
	// What cannot be removed keeps its files, and stops nobody else.
	h.write("stuck", "")
	if _, err := h.Clean(true); err == nil {
		t.Error("nothing about the failure")
	}
	if h.output(done.Name) != "why\n" || !h.has(done.Name) {
		t.Error("lost its output")
	}
	h.remove("stuck")
	h.until("the first runs", func() bool { return h.has(a.Name) })
	if _, err := h.Clean(true); err != nil {
		t.Fatal(err)
	}
	if h.has(done.Name) || !h.has(a.Name) {
		t.Error("containers:", h.has(done.Name), h.has(a.Name))
	}
	if _, err := h.load(done.Name); err == nil {
		t.Error("the finished one is still listed")
	}
	if _, err := os.Stat(filepath.Join(h.dir, "pruned")); err != nil {
		t.Error("unused images were not pruned")
	}
	h.release("a")
	h.succeeded(a.Name)
	h.succeeded(b.Name)
}

func TestCleanWithTheSoftwareDownKeepsWhatHasAContainer(t *testing.T) {
	h := newRig(t).containers()
	done := h.sendBox("d", "mem:10", "exit 1", 0.1)
	h.ended(done.Name)
	plain := h.send("p", "true", 0.1)
	h.succeeded(plain.Name)
	h.write("down", "")
	if _, err := h.Clean(true); err == nil || !strings.Contains(err.Error(), "1 job(s) could not be removed") {
		t.Fatal(err)
	}
	if _, err := h.load(done.Name); err != nil {
		t.Error("forgot a job whose container is there")
	}
	if _, err := h.load(plain.Name); err == nil {
		t.Error("the plain one stayed")
	}
}

func TestAContainerCancelledBeforeAndWhileWaiting(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:1500", h.hold("a"), 2.2)
	b := h.sendBox("b", "mem:10", "echo never", 2.2)
	if err := h.Cancel(b.Name, 0); err != nil {
		t.Fatal(err)
	}
	h.release("a")
	h.succeeded(a.Name)
	if got := h.ended(b.Name).Result; got != "cancelled" || h.has(b.Name) {
		t.Fatal(got)
	}
}

func TestWithoutSoftwareThatRunsContainers(t *testing.T) {
	h := newRig(t)
	for _, c := range []struct {
		installed, want string
	}{
		{"", "no installed extension runs containers; tentacles extend orbstack adds one"},
		{"orbstack", "the extension orbstack there is from before containers: run tentacles extend orbstack again"},
	} {
		if c.installed != "" {
			h.extension(c.installed, "check() { :; }\ninstall() { :; }\n")
		}
		if _, err := h.ReserveImage("p", "alpine", 0, []string{"orbstack"}); err == nil || err.Error() != c.want {
			t.Error(err)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(h.Dir, "jobs")); len(left) != 0 {
		t.Error("a place was taken", left)
	}
}

// The guard cuts while an image downloads: nothing has run, so the job goes
// back to its place.
func TestACutDuringADownload(t *testing.T) {
	h := newRig(t).containers()
	j := h.sendBox("a", "slow", "echo ran", 0.1)
	h.until("it downloads", func() bool { return h.job(j.Name).status() == "starting: downloading the image" })
	h.write("open", "")
	h.write("down", "")
	h.until("it waits again", func() bool { return h.raw(j.Name).State == stateWaiting })
	h.write("downloaded", "")
	h.remove("open")
	h.succeeded(j.Name)
}

// The download ends with the lid open: the command does not start.
func TestTheGuardIsAskedAfterADownload(t *testing.T) {
	h := newRig(t).containers()
	j := h.sendBox("a", "slow", "echo ran", 0.1)
	h.until("it downloads", func() bool { return h.job(j.Name).status() == "starting: downloading the image" })
	h.write("open", "")
	h.write("downloaded", "")
	h.until("it waits again", func() bool { return h.raw(j.Name).State == stateWaiting })
	time.Sleep(500 * time.Millisecond)
	if h.has(j.Name) {
		t.Fatal("started with the lid open")
	}
	h.remove("open")
	h.succeeded(j.Name)
}

// A dispatcher died between pausing a container and writing it down.
func TestAContainerPausedBehindTheFile(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:10", h.hold("a"), 0.1)
	h.until("it runs", func() bool { return h.has(a.Name) })
	if out, err := exec.Command(filepath.Join(h.dir, "docker"), "pause", a.Name).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	h.until("it is resumed", func() bool { return !h.box(a.Name).Paused && !h.job(a.Name).Paused })
	h.release("a")
	h.succeeded(a.Name)
}

// The supervisor removes what succeeded by itself, dispatcher or not.
func TestAContainerThatSucceededGoesWithoutADispatcher(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:10", h.hold("a"), 0.1)
	h.until("it runs", func() bool { return h.has(a.Name) })
	// With its loop, or the loop brings it back.
	h.write("open", "")
	pid := h.dispatcher()
	loop, _ := unix.Getpgid(pid)
	syscall.Kill(-loop, syscall.SIGKILL)
	h.until("the dispatcher is gone", func() bool { return h.dispatcher() == 0 })
	h.release("a")
	h.succeeded(a.Name)
	// Its end is written first, then it goes.
	h.until("its container goes", func() bool { return !h.has(a.Name) })
}

// What another job leaves unused raises a container's limit while it runs.
func TestARunningContainerGetsANewLimit(t *testing.T) {
	h := newRig(t).containers()
	a := h.sendBox("a", "mem:1500", h.hold("a"), 2)
	b := h.sendBox("b", "mem:10", h.hold("b"), 1)
	h.until("both run", func() bool { return h.has(a.Name) && h.has(b.Name) })
	h.release("a")
	h.succeeded(a.Name)
	h.until("the limit is raised", func() bool {
		set, err := os.ReadFile(filepath.Join(h.dir, "limits", b.Name))
		return err == nil && string(set) == strconv.FormatInt(h.raw(b.Name).Cap, 10) && h.raw(b.Name).Cap > 3<<30
	})
	h.release("b")
	h.succeeded(b.Name)
}
