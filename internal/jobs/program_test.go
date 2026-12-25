package jobs

// The whole program, as separate processes: the supervisors and the dispatcher
// are this test binary run again, and the jobs are real commands.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// The race detector makes each process wait a second to exit.
	os.Setenv("GORACE", "atexit_sleep_ms=0")
	if filepath.Base(os.Args[0]) == "docker" {
		fakeDocker(filepath.Dir(os.Args[0]), os.Args[1:])
		return
	}
	engineWait, tidyEvery = 2*time.Second, 200*time.Millisecond
	lateWait = 5 * time.Second
	if len(os.Args) > 2 {
		switch s := testStore(os.Args[2]); os.Args[1] {
		case "supervise":
			if err := s.Run(os.Args[3]); err != nil {
				panic(err)
			}
			return
		case "dispatch":
			tickEvery = 100 * time.Millisecond
			if err := s.RunDispatcher(); err != nil {
				panic(err)
			}
			return
		case "old": // a supervisor of an older version: it only holds the slot
			time.Sleep(time.Minute)
			return
		case "leave": // a child that leaves its group, its session and its parent
			c := exec.Command("/bin/sh", "-c", os.Args[3])
			c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := c.Start(); err != nil {
				panic(err)
			}
			if len(os.Args) > 4 { // the parent stays
				time.Sleep(time.Minute)
			}
			return
		}
	}
	os.Exit(m.Run())
}

// testMac is this Mac, with what a test wants to say read from files.
type testMac struct {
	ThisMac
	dir string
}

func (m testMac) exists(name string) bool {
	_, err := os.Stat(filepath.Join(m.dir, name))
	return err == nil
}

func (m testMac) number(name string, otherwise int64) int64 {
	if b, err := os.ReadFile(filepath.Join(m.dir, name)); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
			return n
		}
	}
	return otherwise
}

func (m testMac) MayRun() bool {
	if len(os.Args) > 1 && os.Args[1] == "supervise" && m.exists("no-supervisor") {
		return false
	}
	return !m.exists("open")
}
func (m testMac) Memory() int64 { return m.number("memory", 6<<30) }
func (testMac) CPUs() int       { return 8 }
func (m testMac) Pressed() bool { return m.exists("pressed") }

// The projects may be on a volume of their own.
func (m testMac) DiskFree(dir string) (int64, error) {
	if filepath.Base(dir) == "projects" && m.exists("disk-projects") {
		return m.number("disk-projects", 0), nil
	}
	return m.number("disk", 50e9), nil
}

// Processes are those of this Mac, but only what a test's jobs take counts.
func (m testMac) Processes() ([]Process, error) {
	all, err := m.ThisMac.Processes()
	real, _ := filepath.EvalSymlinks(m.dir)
	for i := range all {
		if !under(all[i].Cwd, real) {
			all[i].Footprint = 0
		}
	}
	// Others a test makes up: a program and the MiB it takes, on each line.
	more, _ := os.ReadFile(filepath.Join(m.dir, "processes"))
	for n, line := range strings.Split(strings.TrimSpace(string(more)), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			mib, _ := strconv.ParseInt(f[1], 10, 64)
			all = append(all, Process{PID: 1<<30 + n, Path: f[0], Footprint: mib << 20})
		}
	}
	return all, err
}

func testStore(dir string) Store {
	self := os.Args[0]
	return Store{Dir: filepath.Join(dir, "t"), Machine: testMac{dir: dir},
		Supervise: []string{self, "supervise", dir}, Dispatch: []string{self, "dispatch", dir}}
}

type rig struct {
	Store
	t   *testing.T
	dir string
}

func newRig(t *testing.T) rig {
	t.Parallel()
	dir, err := os.MkdirTemp("", "jobs")
	if err != nil {
		t.Fatal(err)
	}
	h := rig{testStore(dir), t, dir}
	t.Cleanup(func() {
		h.write("open", "") // nothing more starts
		if all, err := h.List(); err == nil {
			for _, j := range all {
				if j.live() {
					h.Cancel(j.Name, 0)
				}
			}
		}
		h.until("the dispatcher leaves", func() bool { return h.dispatcher() == 0 })
		sweep(dir)
		removeAll(dir)
	})
	return h
}

// sweep kills whatever still works in a test's folder, as a child that a
// failing test let go would. Only that folder's: it was just made.
func sweep(dir string) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return
	}
	all, _ := ThisMac{}.Processes()
	for _, p := range all {
		if p.PID != os.Getpid() && under(p.Cwd, real) {
			syscall.Kill(p.PID, syscall.SIGKILL)
		}
	}
}

func (h rig) write(name, text string) {
	if err := os.WriteFile(filepath.Join(h.dir, name), []byte(text), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h rig) remove(name string) { os.Remove(filepath.Join(h.dir, name)) }

func (h rig) reserve(project string, files map[string]string) Job {
	h.t.Helper()
	j, err := h.Reserve(project)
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

const gb = 1e9

func (h rig) queue(j Job, script string, memory float64) Job {
	h.t.Helper()
	got, err := h.Queue(j.Name, []string{"sh", "-c", script}, int64(memory*gb))
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h rig) send(project, script string, memory float64) Job {
	h.t.Helper()
	return h.queue(h.reserve(project, nil), script, memory)
}

func (h rig) job(name string) Job {
	h.t.Helper()
	all, err := h.List()
	if err != nil {
		h.t.Fatal(err)
	}
	for _, j := range all {
		if j.Name == name {
			return j
		}
	}
	h.t.Fatal("no job ", name)
	return Job{}
}

func (h rig) until(what string, f func() bool) {
	h.t.Helper()
	for end := time.Now().Add(60 * time.Second); !f(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			var list bytes.Buffer
			h.Print(&list)
			h.t.Fatalf("never: %s\n%s", what, list.String())
		}
	}
}

func (h rig) ended(name string) Job {
	h.t.Helper()
	h.until(name+" ends", func() bool { return !h.job(name).live() })
	return h.job(name)
}

func (h rig) output(name string) string {
	h.t.Helper()
	var b bytes.Buffer
	if err := h.Logs(&b, name, 0, false); err != nil {
		h.t.Fatal(err)
	}
	return b.String()
}

// dispatcher is the pid of this test's dispatcher, or 0.
func (h rig) dispatcher() int {
	b, _ := os.ReadFile(filepath.Join(h.Dir, "dispatcher"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid == 0 || syscall.Kill(pid, 0) != nil {
		return 0
	}
	return pid
}

// hold is a command that waits for release.
func (h rig) hold(name string) string {
	return fmt.Sprintf("until [ -e %s/go-%s ]; do sleep 0.05; done", h.dir, name)
}

func (h rig) release(name string) { h.write("go-"+name, "") }

const heavy = 2.2 // two of them do not fit

func TestTwoSendersAtTheSameMoment(t *testing.T) {
	h := newRig(t)
	var wg sync.WaitGroup
	got := make([]Job, 4)
	for i := range got {
		wg.Go(func() { got[i] = h.send(fmt.Sprintf("p%d", i), "sleep 1; echo ok", heavy) })
	}
	wg.Wait()
	most := 0
	h.until("all end", func() bool {
		running, ended := 0, 0
		for _, j := range got {
			switch now := h.job(j.Name); {
			case now.Result == "running":
				running++
			case !now.live():
				ended++
			}
		}
		most = max(most, running)
		return ended == len(got)
	})
	if most != 1 {
		t.Fatalf("%d ran together, and only one fits", most)
	}
	for _, j := range got {
		if r := h.job(j.Name).Result; r != "succeeded" {
			t.Error(j.Name, r)
		}
	}
}

func TestSeveralAtOnce(t *testing.T) {
	h := newRig(t)
	var all []Job
	for i := range 3 {
		all = append(all, h.send(fmt.Sprintf("p%d", i), h.hold("all"), 0.1))
	}
	for _, j := range all {
		if j.Result != "running" {
			t.Error(j.Name, j.Result, j.Why)
		}
	}
	// One is cancelled, and only that one.
	if err := h.Cancel(all[1].Name, time.Second); err != nil {
		t.Fatal(err)
	}
	if r := h.job(all[0].Name).Result; r != "running" {
		t.Error(r)
	}
	h.release("all")
	for i, want := range []string{"succeeded", "cancelled", "succeeded"} {
		if got := h.ended(all[i].Name).Result; got != want {
			t.Error(i, got)
		}
	}
}

func TestTwoJobsOfOneProject(t *testing.T) {
	h := newRig(t)
	a := h.queue(h.reserve("p", map[string]string{"in": "one"}), h.hold("p")+"; cp in out", 0.1)
	b := h.queue(h.reserve("p", map[string]string{"in": "two"}), h.hold("p")+"; cp in out", 0.1)
	if a.Copy || !b.Copy || a.Name == b.Name {
		t.Fatalf("%+v %+v", a, b)
	}
	h.release("p")
	for _, c := range []struct {
		job  Job
		want string
	}{{a, "one"}, {b, "two"}} {
		h.ended(c.job.Name)
		rel, name, _, err := h.Folder("p", c.job.Name)
		if out, _ := os.ReadFile(filepath.Join(h.Dir, rel, "out")); err != nil || name != c.job.Name || string(out) != c.want {
			t.Errorf("%s: %q %v, want %q", c.job.Name, out, err, c.want)
		}
	}
	// Without a name, the latest.
	if _, name, _, _ := h.Folder("p", ""); name != b.Name {
		t.Error(name)
	}
}

func TestAWaitingJobKeepsItsFiles(t *testing.T) {
	h := newRig(t)
	first := h.send("other", h.hold("other"), heavy)
	j := h.queue(h.reserve("p", map[string]string{"in": "as sent"}), "cat in", heavy)
	if j.Result != "waiting" || !strings.Contains(j.Why, "memory") {
		t.Fatalf("%+v", j)
	}
	h.until("its own copy", func() bool { return h.job(j.Name).Copy })
	// Something writes over the project folder meanwhile.
	os.WriteFile(filepath.Join(h.Dir, "projects", "p", "in"), []byte("sent later"), 0o644)
	// Nobody is connected: only the dispatcher is left.
	h.release("other")
	h.ended(first.Name)
	h.ended(j.Name)
	if out := h.output(j.Name); out != "as sent" {
		t.Fatalf("%q", out)
	}
}

// killJob does what the guard does to a job: its processes die, and its
// supervisor, which is this program, is spared.
func (h rig) killJob(name string) {
	h.t.Helper()
	h.until(name+" has a process", func() bool { return h.job(name).PID != 0 })
	syscall.Kill(-h.job(name).PID, syscall.SIGKILL)
}

func TestNothingStartsWhileStoppedAndTheQueueGoesOnByItself(t *testing.T) {
	h := newRig(t)
	a := h.send("a", "sleep 60", heavy)
	b := h.queue(h.reserve("b", map[string]string{"in": "kept"}), "cat in", heavy)
	if a.Result != "running" || b.Result != "waiting" {
		t.Fatal(a.Result, b.Result)
	}
	h.write("open", "")
	h.killJob(a.Name)
	h.ended(a.Name)
	// There is room now, and someone looks: still nothing may start.
	h.until("it says why", func() bool { return strings.Contains(h.job(b.Name).Why, "stopped") })
	time.Sleep(time.Second)
	if r := h.job(b.Name).Result; r != "waiting" {
		t.Fatal("started while stopped: ", r)
	}
	h.remove("open")
	if e := h.ended(b.Name); e.Result != "succeeded" {
		t.Fatalf("%+v", e)
	}
	if h.job(a.Name).Result != "killed" || h.output(b.Name) != "kept" {
		t.Fatal(h.job(a.Name).Result, h.output(b.Name))
	}
}

func TestTheDispatcherDies(t *testing.T) {
	h := newRig(t)
	a := h.send("a", h.hold("a"), heavy)
	b := h.send("b", "echo b", heavy)
	first := h.dispatcher()
	if first == 0 {
		t.Fatal("none")
	}
	syscall.Kill(first, syscall.SIGKILL)
	h.until("gone", func() bool { return h.dispatcher() == 0 })
	if r := h.job(b.Name).Result; r != "waiting" {
		t.Fatal(r)
	}
	h.Revive() // any command does it
	h.until("it is back", func() bool { return h.dispatcher() != 0 })
	h.release("a")
	for _, name := range []string{a.Name, b.Name} {
		if r := h.ended(name).Result; r != "succeeded" {
			t.Error(name, r)
		}
	}
	// Nothing stays behind when there is nothing to do.
	h.until("it leaves", func() bool { return h.dispatcher() == 0 })
}

func TestPausedJobsGoOn(t *testing.T) {
	h := newRig(t)
	a := h.send("a", h.hold("a"), 0.1)
	b := h.send("b", "while :; do date > alive; sleep 0.05; done & "+h.hold("b")+"; kill $!", 0.1)
	h.write("disk", "500000000")
	h.until("the newest pauses", func() bool { return h.job(b.Name).Paused })
	var list bytes.Buffer
	h.Print(&list)
	if !strings.Contains(list.String(), "paused: the jobs' disk is almost full") {
		t.Error(list.String())
	}
	// Frozen, with its children.
	alive := filepath.Join(h.Path(h.job(b.Name)), "alive")
	time.Sleep(300 * time.Millisecond)
	os.Remove(alive)
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(alive); err == nil {
		t.Error("a child of the paused job still runs")
	}
	if h.job(a.Name).Paused {
		t.Error("both paused")
	}
	// The disk stays full, and it goes on all the same once it is alone.
	h.release("a")
	h.release("b")
	h.ended(a.Name)
	if e := h.ended(b.Name); e.Result != "succeeded" {
		t.Fatalf("%+v", e)
	}
}

// older is a job started by the version before this one: a file without a
// state, and the one slot it held.
func (h rig) older(project string) (name string, stop func()) {
	h.t.Helper()
	name = project + "-0101-000000"
	for _, dir := range []string{filepath.Join(h.Dir, "jobs", name), filepath.Join(h.Dir, "projects", project)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			h.t.Fatal(err)
		}
	}
	c := exec.Command(os.Args[0], "old", h.dir)
	c.Dir = filepath.Join(h.Dir, "projects", project)
	slot, err := os.OpenFile(filepath.Join(h.Dir, "running"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		h.t.Fatal(err)
	}
	defer slot.Close()
	if err := syscall.Flock(int(slot.Fd()), syscall.LOCK_EX); err != nil {
		h.t.Fatal(err)
	}
	slot.WriteString(name)
	c.ExtraFiles = []*os.File{slot}
	if err := c.Start(); err != nil {
		h.t.Fatal(err)
	}
	old := fmt.Sprintf(`{"name":%q,"project":%q,"command":["sleep","60"],"started":"2026-01-01T00:00:00Z"}`, name, project)
	if err := os.WriteFile(filepath.Join(h.Dir, "jobs", name, "job.json"), []byte(old), 0o600); err != nil {
		h.t.Fatal(err)
	}
	stop = func() { c.Process.Kill(); c.Wait() }
	h.t.Cleanup(stop)
	return name, stop
}

func TestAnOlderVersionsJob(t *testing.T) {
	h := newRig(t)
	old, stop := h.older("p")
	if r := h.job(old).Result; r != "running" {
		t.Fatal(r)
	}
	// Its folder is in use, and it is left alone.
	j := h.send("p", "true", 0.1)
	if !j.Copy {
		t.Fatalf("%+v", j)
	}
	h.Clean(false)
	h.job(old)
	stop()
	if r := h.job(old).Result; r != "interrupted" {
		t.Error(r)
	}
	h.ended(j.Name)
}

func TestAnOlderCommandOnThisMac(t *testing.T) {
	h := newRig(t)
	// As today: ready, then the files, then start.
	if err := h.Ready("p"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(h.Dir, "projects", "p", "in"), []byte("x"), 0o644)
	name, err := h.Start("p", []string{"sh", "-c", "cat in; " + h.hold("old")})
	if err != nil {
		t.Fatal(err)
	}
	// Refused while any job lives, with today's words.
	for what, err := range map[string]error{"ready": h.Ready("q"), "start": second(h.Start("p", []string{"true"}))} {
		if err == nil || !strings.HasPrefix(err.Error(), "a job is already running: ") {
			t.Error(what, err)
		}
	}
	h.release("old")
	if e := h.ended(name); e.Result != "succeeded" || e.Copy || h.output(name) != "x" {
		t.Fatalf("%+v", e)
	}
	if err := h.Ready("p"); err != nil {
		t.Fatal(err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestOutputAfterTheEnd(t *testing.T) {
	h := newRig(t)
	j := h.send("a", "echo 1; echo 2; echo 3; echo bad >&2; exit 3", 0.1)
	if r := h.ended(j.Name).Result; r != "failed (exit code 3)" {
		t.Fatal(r)
	}
	if out := h.output(j.Name); out != "1\n2\n3\nbad\n" {
		t.Errorf("%q", out)
	}
	var b bytes.Buffer
	if err := h.Logs(&b, "", 2, false); err != nil || b.String() != "3\nbad\n" {
		t.Errorf("%q %v", b.String(), err)
	}
}

func TestACommandThatCannotStart(t *testing.T) {
	h := newRig(t)
	j, err := h.Queue(h.reserve("a", nil).Name, []string{"no-such-command-here"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r := h.ended(j.Name).Result; r != "failed (exit code 127)" {
		t.Fatal(r)
	}
}

func TestCancelBeforeAndWhileWaiting(t *testing.T) {
	h := newRig(t)
	a := h.send("a", h.hold("a"), heavy)
	b := h.send("b", "echo ran", heavy)
	if err := h.Cancel(b.Name, 0); err != nil {
		t.Fatal(err)
	}
	if e := h.job(b.Name); e.Result != "cancelled" || !e.Started.IsZero() {
		t.Fatalf("%+v", e)
	}
	h.release("a")
	h.ended(a.Name)
	if h.output(b.Name) != "" {
		t.Error("it ran")
	}
	if h.Cancel(a.Name, 0) == nil {
		t.Error("cancelled a finished job")
	}
	// Cancelled while its files arrive: the folder stays taken until then.
	c := h.reserve("c", nil)
	if err := h.Cancel(c.Name, 0); err != nil {
		t.Fatal(err)
	}
	if next := h.reserve("c", nil); next.Folder == c.Folder {
		t.Error("two uploads into one folder")
	}
	if _, err := h.Queue(c.Name, []string{"true"}, 0); err == nil {
		t.Error("a cancelled job got in line")
	}
}

func TestCleanSparesLiveJobs(t *testing.T) {
	h := newRig(t)
	done := h.send("d", "exit 1", 0.1)
	h.ended(done.Name)
	a := h.send("a", h.hold("a"), heavy)
	b := h.send("b", "echo result > out", heavy)
	if _, err := h.Clean(true); err != nil {
		t.Fatal(err)
	}
	all, _ := h.List()
	if len(all) != 2 {
		t.Fatal(all)
	}
	if _, err := os.Stat(h.Path(h.job(a.Name))); err != nil {
		t.Error("the folder of a live job is gone")
	}
	h.release("a")
	h.ended(a.Name)
	h.ended(b.Name)
	// Results in a folder of its own stay until asked for.
	kept, err := h.Clean(false)
	if err != nil || kept != 1 {
		t.Fatal(kept, err)
	}
	all, _ = h.List()
	if len(all) != 1 || all[0].Name != b.Name {
		t.Fatal(all)
	}
	if out, _ := os.ReadFile(filepath.Join(h.Path(all[0]), "out")); string(out) != "result\n" {
		t.Error("clean deleted a result")
	}
	if _, err := h.Clean(true); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(h.Dir, "projects", ".copies")); len(left) != 0 {
		t.Error(left)
	}
}

// The dispatcher dies between saying that a job starts and starting it, or a
// supervisor dies after its command began: neither runs twice.
func TestAJobWhoseStartNobodySaw(t *testing.T) {
	h := newRig(t)
	h.write("open", "")
	never := h.send("p", "echo x >> ran", 0.1)
	began := h.send("q", "echo x >> ran", 0.1)
	for name, state := range map[string]string{never.Name: stateStarting, began.Name: stateRunning} {
		if err := h.change(name, func(j *Job) error { j.State = state; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	h.remove("open")
	h.Revive()
	if r := h.ended(never.Name).Result; r != "succeeded" {
		t.Error("never began:", r)
	}
	if r := h.ended(began.Name).Result; r != "interrupted" {
		t.Error("had begun:", r)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Path(h.job(never.Name)), "ran")); string(b) != "x\n" {
		t.Errorf("%q", b)
	}
}

func TestReadOnlyFoldersAreDeleted(t *testing.T) {
	h := newRig(t)
	base := filepath.Join(h.Dir, "projects", "p")
	outside := filepath.Join(h.dir, "outside")
	os.Mkdir(outside, 0o555)
	first := h.send("p", h.hold("p"), 0.1)
	j := h.send("p", "mkdir -p cache/m; touch cache/m/f; chmod 555 cache/m; ln -s "+outside+" link", 0.1)
	h.release("p")
	h.ended(first.Name)
	h.ended(j.Name)
	if _, err := h.Clean(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(h.Path(j)); err == nil {
		t.Error("the copy is still there")
	}
	if _, err := os.Lstat(base); err == nil {
		t.Error("the project copy is still there")
	}
	if fi, err := os.Stat(outside); err != nil || fi.Mode().Perm() != 0o555 {
		t.Error("it followed a link", err)
	}
}

func TestSaysWhyWhileStopped(t *testing.T) {
	h := newRig(t)
	j := h.reserve("p", nil)
	h.write("open", "")
	got := h.queue(j, "true", 0.1)
	if got.Result != "waiting" || got.Why != "the Mac is stopped, or its guard does not answer" {
		t.Fatalf("%+v", got)
	}
	h.remove("open")
	h.ended(j.Name)
}

func TestPullWarnsAboutASharedFolder(t *testing.T) {
	h := newRig(t)
	a := h.send("p", "true", 0.1)
	h.ended(a.Name)
	time.Sleep(10 * time.Millisecond)
	b := h.send("p", "printf 'a\tb\n'\ntrue", 0.1)
	h.ended(b.Name)
	if _, _, warning, err := h.Folder("p", a.Name); err != nil || !strings.Contains(warning, b.Name) {
		t.Error(warning, err)
	}
	var list bytes.Buffer
	h.Print(&list)
	if strings.Count(list.String(), "\n") != 3 {
		t.Errorf("a command broke the table:\n%s", list.String())
	}
	if _, _, _, err := h.Folder("q", a.Name); err == nil {
		t.Error("a job of another project")
	}
}

func TestWhatCannotBeDeletedKeepsItsFile(t *testing.T) {
	h := newRig(t)
	first := h.send("p", h.hold("p"), 0.1)
	j := h.send("p", "echo why; touch stuck; chflags uchg stuck; exit 1", 0.1)
	h.release("p")
	h.ended(first.Name)
	h.ended(j.Name)
	stuck := filepath.Join(h.Path(j), "stuck")
	defer exec.Command("chflags", "nouchg", stuck).Run()
	if _, err := h.Clean(true); err == nil {
		t.Error("nothing about the failure")
	}
	if h.output(j.Name) != "why\n" {
		t.Error("lost its output")
	}
	// It stops nobody else.
	if r := h.ended(h.send("other", "true", 0.1).Name).Result; r != "succeeded" {
		t.Error(r)
	}
}

// Children that leave the group, the session or their parent are the job's
// all the same: cancel reaches them, and so does the end of the job.
func TestChildrenThatLeftAreReached(t *testing.T) {
	for name, c := range map[string]struct{ stays, cancel bool }{
		"new session, parent alive, cancelled": {true, true},
		"new session, orphaned, cancelled":     {false, true},
		"new session, orphaned, at the end":    {false, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRig(t)
			child := "while :; do date > alive; sleep 0.05; done"
			script := fmt.Sprintf("%q leave %s '%s'", os.Args[0], h.dir, child)
			if c.stays {
				script += " stay"
			}
			if c.cancel {
				script += "; sleep 60"
			} else {
				script += "; " + h.hold("end")
			}
			j := h.send("p", script, 0.1)
			alive := filepath.Join(h.Path(j), "alive")
			h.until("the child runs", func() bool { _, err := os.Stat(alive); return err == nil })
			if c.cancel {
				if err := h.Cancel(j.Name, time.Second); err != nil {
					t.Fatal(err)
				}
			} else {
				h.release("end")
			}
			h.ended(j.Name)
			time.Sleep(200 * time.Millisecond)
			os.Remove(alive)
			time.Sleep(400 * time.Millisecond)
			if _, err := os.Stat(alive); err == nil {
				t.Fatal("a child that left survived")
			}
		})
	}
}

// What a job takes is its whole tree, a child that left included.
func TestFootprintIsOfTheWholeTree(t *testing.T) {
	h := newRig(t)
	j := h.send("p", fmt.Sprintf("%q leave %s 'sleep 30' ; sleep 30", os.Args[0], h.dir), 0.1)
	h.until("the peak is measured", func() bool { return h.job(j.Name).PeakMemory > 0 && len(h.job(j.Name).Tree) >= 3 })
}

func TestLogsOfAWaitingJob(t *testing.T) {
	h := newRig(t)
	a := h.send("a", h.hold("a"), heavy)
	b := h.send("b", "echo b", heavy)
	var said, out bytes.Buffer
	h.Store.Err = &said
	if err := h.Logs(&out, b.Name, 0, false); err != nil || out.Len() != 0 || !strings.HasPrefix(said.String(), "waiting: ") {
		t.Fatal(err, out.String(), said.String())
	}
	done := make(chan error)
	go func() { done <- h.Logs(&out, b.Name, 0, true) }()
	h.release("a")
	if err := <-done; err != nil || out.String() != "b\n" {
		t.Fatal(err, out.String())
	}
	h.ended(a.Name)
}
