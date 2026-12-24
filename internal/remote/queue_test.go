package remote

import (
	"errors"
	"strings"
	"testing"
)

// newMac answers like a Mac that runs several jobs, and queue says how the job
// is doing.
func newMac(queue string) string {
	return `case "$last" in
*"job reserve"*) echo '{"name":"my-project-1","folder":".tentacles/projects/.copies/my-project-1"}' ;;
*"job queue"*) echo '` + queue + `' ;;
*"job folder"*) echo 'tentacles: later used the same folder later: the files may be its' >&2; echo '{"job":"my-project-1","folder":".tentacles/projects/.copies/my-project-1"}' ;;
esac`
}

// olderMac is one of the version before, which knows neither.
const olderMac = `case "$last" in
*"job reserve"*) echo 'tentacles: unknown job command: reserve' >&2; exit 1 ;;
*"job folder"*) echo 'tentacles: unknown job command: folder' >&2; exit 1 ;;
*"job start"*) echo my-project-0102-030405 ;;
esac`

func (f *fake) last(tool, containing string) string {
	found := ""
	for _, l := range f.calls() {
		if strings.HasPrefix(l, tool+" ") && strings.Contains(l, containing) {
			found = l
		}
	}
	return found
}

func TestQueueOnAMacThatRunsSeveral(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", newMac(`{"name":"my-project-1","state":"waiting","why":"needs 2.0 GB of memory, 1.0 GB are free"}`))
	r := f.client()
	r.Dir, r.Memory = project(t), 2
	got, err := r.QueueJob(t.Context(), []string{"sh", "-c", "it's"})
	if err != nil || got.Name != "my-project-1" || got.State != "waiting" || got.Why != "needs 2.0 GB of memory, 1.0 GB are free" || f.out.String() != "" {
		t.Fatal(got, err, f.out.String())
	}
	if l := f.last("ssh", "job queue"); !strings.HasSuffix(l, `job queue '--memory=2' '--' 'my-project-1' 'sh' '-c' 'it'\''s']`) {
		t.Fatal(l)
	}
	if l := f.last("rsync", ""); !strings.HasSuffix(l, "[jobs@office-mac.local:.tentacles/projects/.copies/my-project-1/]") {
		t.Fatal(l)
	}
	if all, _ := Projects(); all["my-project"] != r.Dir {
		t.Fatal(all)
	}
	// The command prints the name, and why it waits apart.
	var said strings.Builder
	r.Err, r.Memory = &said, 0
	if err := r.Run(t.Context(), []string{"true"}); err != nil || f.out.String() != "my-project-1\n" || said.String() != "waiting: needs 2.0 GB of memory, 1.0 GB are free\n" {
		t.Fatalf("%v %q %q", err, f.out.String(), said.String())
	}
	if l := f.last("ssh", "job queue"); strings.Contains(l, "memory=") {
		t.Fatal(l)
	}
}

func TestQueueOnAnOlderMac(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", olderMac)
	r := f.client()
	r.Dir, r.Memory = project(t), 2
	got, err := r.QueueJob(t.Context(), []string{"true"})
	if err != nil || got.Name != "my-project-0102-030405" || got.State != "running" || got.Why != "" {
		t.Fatal(got, err)
	}
	for _, step := range [][2]string{{"ssh", "job ready 'my-project'"}, {"rsync", ":.tentacles/projects/my-project/]"}, {"ssh", "job start 'my-project' 'true'"}} {
		if f.last(step[0], step[1]) == "" {
			t.Error("missing", step, f.calls())
		}
	}
	// One at a time there, with today's message.
	f.write("ssh.sh", olderMac+`
case "$last" in *"job ready"*) echo 'tentacles: a job is already running: p-1' >&2; exit 1 ;; esac`)
	if _, err := r.QueueJob(t.Context(), []string{"true"}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

// The other Mac is asked about the memory before anything is copied, and a
// refusal there gives the place back.
func TestARefusedQueueGivesThePlaceBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		code   int
		forget bool
	}{{"refused", 1, true}, {"cut off", 255, false}} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			f.write("ssh.sh", newMac("")+`
case "$last" in *"job queue"*) `+says(c.code, "tentacles: no")+` ;; esac`)
			r := f.client()
			r.Dir, r.Memory = project(t), 2
			if _, err := r.QueueJob(t.Context(), []string{"true"}); err == nil {
				t.Fatal("no error")
			}
			if l := f.last("ssh", "job reserve"); !strings.HasSuffix(l, "job reserve '--memory=2' 'my-project']") {
				t.Fatal(l)
			}
			if got := f.last("ssh", "job forget") != ""; got != c.forget {
				t.Fatal("forget:", got)
			}
		})
	}
}

// An older Mac knows neither --memory nor --job: it is said, not swallowed.
func TestWhatAnOlderMacIgnoresIsSaid(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", olderMac)
	r := f.client()
	r.Dir, r.Memory, r.Job = project(t), 2, "x-1"
	if err := errors.Join(r.Run(t.Context(), []string{"true"}), r.Pull(t.Context(), "dist")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--memory was ignored", "--job was ignored"} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("missing %q in %q", want, f.out.String())
		}
	}
}

func TestAFailedCopyGivesThePlaceBack(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", newMac(""))
	f.write("rsync.sh", says(255, "ssh: connect to host office-mac.local port 22: Connection refused"))
	r := f.client()
	r.Dir = project(t)
	if _, err := r.QueueJob(t.Context(), []string{"true"}); !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
	if f.last("ssh", "job forget 'my-project-1'") == "" || f.last("ssh", "job queue") != "" {
		t.Fatal(f.calls())
	}
}

// What comes from the other Mac goes into a command line here.
func TestAFolderOutsideTheJobsIsRefused(t *testing.T) {
	for _, bad := range []string{"", "/etc", ".tentacles/projects/../..", ".tentacles/projects/a b", ".ssh", ".tentacles/projects/a/b"} {
		f := newFake(t)
		f.write("ssh.sh", `case "$last" in *"job reserve"*) echo '{"name":"p-1","folder":"`+bad+`"}' ;; esac`)
		r := f.client()
		r.Dir = project(t)
		if _, err := r.QueueJob(t.Context(), []string{"true"}); err == nil || f.last("rsync", "") != "" {
			t.Error("accepted", bad, err)
		}
	}
}

func TestPullFromTheFolderOfAJob(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", newMac(""))
	r := f.client()
	r.Dir, r.Job = project(t), "my-project-1"
	if err := r.Pull(t.Context(), "dist"); err != nil {
		t.Fatal(err)
	}
	if l := f.last("ssh", "job folder"); !strings.HasSuffix(l, "job folder '--job=my-project-1' 'my-project']") {
		t.Fatal(l)
	}
	if l := f.last("rsync", ""); !strings.Contains(l, "[jobs@office-mac.local:.tentacles/projects/.copies/my-project-1/dist]") {
		t.Fatal(l)
	}
	if !strings.Contains(f.out.String(), "the files may be its") {
		t.Fatal("no warning", f.out.String())
	}
	f.write("ssh.sh", olderMac)
	if err := r.PullTo(t.Context(), "other", "dist"); err != nil {
		t.Fatal(err)
	}
	if l := f.last("rsync", ""); !strings.Contains(l, "[jobs@office-mac.local:.tentacles/projects/other/dist]") {
		t.Fatal(l)
	}
}
