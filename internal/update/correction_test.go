package update

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// At logout or shutdown the script is told to stop. Between the two renames
// there is no app at its place, so it must finish first.
func TestASignalBetweenTheRenamesDoesNotLoseTheApp(t *testing.T) {
	for _, sig := range []string{"TERM", "HUP", "INT"} {
		t.Run(sig, func(t *testing.T) {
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
			// The first rename is the only one to a .old name: signal the script there.
			mv := writeOpen(t, `/bin/mv "$@"; case "$2" in *.old) kill -`+sig+` $PPID; sleep 0.3 ;; esac`)
			gone := exec.Command("/usr/bin/true")
			_ = gone.Run()
			cmd := exec.Command("/bin/bash", "install.sh", strconv.Itoa(gone.Process.Pid), newApp, dest, "Demo")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "UPDATER_MV=" + mv, "UPDATER_OPEN=" + writeOpen(t, "exit 0"), "UPDATER_LAUNCH_WAIT=1"}
			out, _ := cmd.CombinedOutput()
			if _, err := os.Stat(filepath.Join(dest, "marker")); err != nil {
				t.Fatalf("no app is left at its place:\n%s", out)
			}
			if !strings.Contains(string(out), "restored the previous version") {
				t.Errorf("the script did not finish:\n%s", out)
			}
		})
	}
}

// The sums come the same way as the app, so TLS is what says where both are from.
func TestARedirectOffHTTPSIsRefused(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "over http") }))
	defer plain.Close()
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "over https") }))
	defer elsewhere.Close()
	for to, ok := range map[string]bool{plain.URL: false, elsewhere.URL: true} {
		from := httptest.NewTLSServer(http.RedirectHandler(to, http.StatusFound))
		g := newGitHub("owner/demo")
		g.BaseURL, g.Client.Transport = from.URL, from.Client().Transport
		var got string
		err := g.Download(context.Background(), Asset{ID: 1}, func(r io.Reader) error {
			b, err := io.ReadAll(r)
			got = string(b)
			return err
		})
		from.Close()
		if ok && got != "over https" {
			t.Errorf("another https host: %q %v", got, err)
		}
		if !ok && (got != "" || Kind(err) != "network") {
			t.Errorf("http: got %q, err %v", got, err)
		}
	}
}

// SHA256SUMS belongs to the command, for the installers already out there.
func TestTheAppsSumHasItsOwnFile(t *testing.T) {
	if sumsName != "Tentacles-SHA256SUMS" {
		t.Errorf("sumsName = %s", sumsName)
	}
}
