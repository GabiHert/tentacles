package daemon

import (
	"os/exec"
	"strings"
	"testing"
)

// The daemon runs as root and protects the owner: it links only what that
// takes, never the job queue or what talks to other Macs.
func TestWhatTheDaemonLinks(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	allowed := " daemon policy procs report sensors "
	for _, p := range strings.Fields(string(out)) {
		if name, ours := strings.CutPrefix(p, "tentacles/internal/"); ours && !strings.Contains(allowed, " "+name+" ") {
			t.Error("the daemon links", p)
		}
	}
}
