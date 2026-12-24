package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPlistIsValid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.plist")
	if err := os.WriteFile(p, []byte(plist("ana")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/plutil", "-lint", p).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestValidUser(t *testing.T) {
	for name, want := range map[string]bool{"ana": true, "": false, "-x": false, "a</string>": false, "a b": false} {
		if validUser.MatchString(name) != want {
			t.Errorf("%q: want %t", name, want)
		}
	}
}
