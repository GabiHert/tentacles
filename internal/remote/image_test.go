package remote

import (
	"errors"
	"strings"
	"testing"
)

func TestRunningAContainerJob(t *testing.T) {
	f := newFake(t)
	f.write("ssh.sh", newMac(`{"name":"my-project-1","state":"running"}`))
	var said strings.Builder
	r := f.client()
	r.Dir, r.Err, r.Memory, r.Image, r.Keep, r.Wait = project(t), &said, 2, "node:22", true, true
	if err := r.Run(t.Context(), []string{"npm", "test"}); err != nil {
		t.Fatal(err)
	}
	if l := f.last("ssh", "job reserve"); !strings.HasSuffix(l, "job reserve '--image=node:22' '--containers=orbstack' '--memory=2' 'my-project']") {
		t.Fatal(l)
	}
	if l := f.last("ssh", "job queue"); !strings.HasSuffix(l, "job queue '--memory=2' '--keep' '--wait' '--' 'my-project-1' 'npm' 'test']") {
		t.Fatal(l)
	}
	if f.out.String() != "my-project-1\n" || !strings.Contains(said.String(), "only /app stays") {
		t.Fatalf("%q %q", f.out.String(), said.String())
	}
	// The app does not wait for a download.
	r.Keep = false
	if _, err := r.QueueJob(t.Context(), []string{"true"}); err != nil {
		t.Fatal(err)
	}
	if l := f.last("ssh", "job queue"); strings.Contains(l, "--wait") || strings.Contains(l, "--keep") {
		t.Fatal(l)
	}
	// A plain job says nothing about /app.
	said.Reset()
	r.Image = ""
	if err := r.Run(t.Context(), []string{"true"}); err != nil || said.String() != "" {
		t.Fatal(err, said.String())
	}
}

// A Mac from before containers runs nothing, and nothing is copied to it.
func TestAContainerJobOnAnOlderMac(t *testing.T) {
	for name, script := range map[string]string{
		"one job at a time": olderMac,
		"no images":         `case "$last" in *"job reserve"*) echo 'flag provided but not defined: -image' >&2; exit 1 ;; esac`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.write("ssh.sh", script)
			r := f.client()
			r.Dir, r.Image = project(t), "alpine"
			err := r.Run(t.Context(), []string{"true"})
			if !errors.Is(err, ErrTooOld) || !strings.Contains(err.Error(), "update it") {
				t.Fatal(err)
			}
			if f.last("rsync", "") != "" || f.last("ssh", "job ready") != "" {
				t.Fatal(f.calls())
			}
		})
	}
}
