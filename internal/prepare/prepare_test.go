package prepare

import (
	"os"
	"os/exec"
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
