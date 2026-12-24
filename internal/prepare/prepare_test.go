package prepare

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHClosesPasswordForJobUserOnly(t *testing.T) {
	dir := t.TempDir()
	key, inc, conf := filepath.Join(dir, "key"), filepath.Join(dir, "inc.conf"), filepath.Join(dir, "conf")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	os.WriteFile(inc, []byte(sshdConfig("ana")), 0o644)
	os.WriteFile(conf, []byte("HostKey "+key+"\nInclude "+inc+"\nX11Forwarding yes\n"), 0o644)
	for who, want := range map[string]string{"ana": "no", "owner": "yes"} {
		out, err := exec.Command("/usr/sbin/sshd", "-T", "-f", conf, "-C", "user="+who+",host=h,addr=1.2.3.4").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		for _, line := range []string{"passwordauthentication " + want, "kbdinteractiveauthentication " + want, "x11forwarding yes"} {
			if !strings.Contains(string(out), line+"\n") {
				t.Errorf("%s: missing %q", who, line)
			}
		}
	}
}

func TestIsMounted(t *testing.T) {
	for path, want := range map[string]bool{"/": true, "/usr": false, t.TempDir(): false, "/Volumes/nothing-here": false} {
		if got, err := isMounted(path); err != nil || got != want {
			t.Errorf("%s: got %t, %v", path, got, err)
		}
	}
}

func TestVerifyOrbRejectsOtherSigners(t *testing.T) {
	if verifyOrb("/System/Applications/Calculator.app") == nil {
		t.Fatal("accepted an app from someone else")
	}
}

// TestRealSetup uses the network and a disk image: TENTACLES_SLOW=1 go test ./internal/prepare
func TestRealSetup(t *testing.T) {
	if os.Getenv("TENTACLES_SLOW") == "" {
		t.Skip("slow")
	}
	t.Run("volume", func(t *testing.T) {
		img, mnt := filepath.Join(t.TempDir(), "d.sparseimage"), filepath.Join(t.TempDir(), "m")
		if _, err := run("/usr/bin/hdiutil", "create", "-size", "8g", "-type", "SPARSE", "-fs", "APFS", "-volname", "TentTest", img); err != nil {
			t.Fatal(err)
		}
		if _, err := run("/usr/bin/hdiutil", "attach", "-nobrowse", "-mountpoint", mnt, img); err != nil {
			t.Fatal(err)
		}
		defer run("/usr/bin/hdiutil", "detach", "-force", mnt)
		c, err := containerOf(mnt)
		if err != nil {
			t.Fatal(err)
		}
		if err := addVolume(c, "TentTestJobs", 5); err != nil {
			t.Fatal(err)
		}
		out, err := run("/usr/sbin/diskutil", "apfs", "list", c)
		if err != nil || !strings.Contains(string(out), "TentTestJobs") || !strings.Contains(string(out), "5000003584") && !strings.Contains(string(out), "5.0 GB") && !strings.Contains(string(out), "5.4 GB") {
			t.Fatalf("%v\n%s", err, out)
		}
	})
	t.Run("orbstack", func(t *testing.T) {
		u, err := user.Current()
		if err != nil {
			t.Fatal(err)
		}
		app := filepath.Join(t.TempDir(), "OrbStack.app")
		if err := installOrb(app, u.Username); err != nil {
			t.Fatal(err)
		}
		if err := verifyOrb(app); err != nil {
			t.Fatal(err)
		}
	})
}
