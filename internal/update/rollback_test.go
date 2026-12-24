package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The new app did not start, and the person logs out while it is undone. The
// third rename takes the new app away, the fourth puts the old one back.
func TestASignalInTheLastRollbackDoesNotLoseTheApp(t *testing.T) {
	for _, at := range []string{"3-before", "3-after", "4-before", "4-after"} {
		for _, sig := range []string{"TERM", "HUP", "INT"} {
			t.Run(at+" "+sig, func(t *testing.T) {
				root := t.TempDir()
				dest, newApp := filepath.Join(root, "Demo.app"), filepath.Join(root, "staged", "Demo.app")
				for dir, marker := range map[string]string{dest: "old", newApp: "new"} {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(marker), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				n, when, _ := strings.Cut(at, "-")
				signal := `[ $n = ` + n + ` ] && { kill -` + sig + ` $PPID; sleep 0.1; }`
				before, after := signal, ""
				if when == "after" {
					before, after = "", signal
				}
				count := filepath.Join(root, "count")
				mv := writeOpen(t, `n=$(($(cat "`+count+`" 2>/dev/null || echo 0) + 1)); echo $n >"`+count+`"
`+before+`
/bin/mv "$@"; r=$?
`+after+`
exit $r`)
				gone := exec.Command("/usr/bin/true")
				_ = gone.Run()
				cmd := exec.Command("/bin/bash", "install.sh", strconv.Itoa(gone.Process.Pid), newApp, dest, "Demo")
				cmd.Env = []string{"PATH=/usr/bin:/bin", "UPDATER_MV=" + mv, "UPDATER_OPEN=" + writeOpen(t, "exit 0"),
					"UPDATER_LAUNCH_WAIT=1", "UPDATER_LAUNCH_SETTLE=0"}
				out, _ := cmd.CombinedOutput()
				if b, err := os.ReadFile(filepath.Join(dest, "marker")); err != nil || string(b) != "old" {
					t.Fatalf("the previous app is not at its place (%q, %v):\n%s", b, err, out)
				}
				if !strings.Contains(string(out), "restored the previous version") {
					t.Errorf("the script did not finish:\n%s", out)
				}
			})
		}
	}
}
