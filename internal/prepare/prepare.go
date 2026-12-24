// Package prepare turns a Mac into one that takes jobs. It runs there, as
// root, and every step can be repeated safely.
package prepare

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"tentacles/internal/install"
)

const (
	volume     = "/Volumes/Jobs"
	sshdDropIn = "/etc/ssh/sshd_config.d/050-tentacles.conf"
	orbApp     = "/Applications/OrbStack.app"
	orbURL     = "https://orbstack.dev/download/stable/latest/arm64"
	// orbSigner accepts only an app signed by OrbStack's developer.
	orbSigner = `=anchor apple generic and certificate leaf[subject.OU] = "HUAQ24HBR6"`
	spareGB   = 10 // left for the owner after the jobs volume is full
)

func Run(username string, diskGB int) error {
	if os.Geteuid() != 0 {
		return errors.New("run it with sudo")
	}
	if runtime.GOARCH != "arm64" {
		return errors.New("this needs a Mac with Apple Silicon")
	}
	if diskGB < 5 {
		return errors.New("the jobs disk needs at least 5 GB")
	}
	u, err := user.Lookup(username)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	if uid < 500 {
		return fmt.Errorf("%s is not a regular user", username)
	}
	if groups, err := u.GroupIds(); err != nil || !slices.Contains(groups, "80") {
		return fmt.Errorf("%s must be an administrator of this Mac", username)
	}
	for _, s := range []struct {
		name string
		do   func() error
	}{
		{"key-only SSH for " + username, func() error { return secureSSH(username) }},
		{fmt.Sprintf("Jobs volume, capped at %d GB", diskGB), func() error { return makeVolume(uid, diskGB) }},
		{"OrbStack", func() error { return installOrb(orbApp, username) }},
		{"daemon", func() error { return install.Install(username) }},
	} {
		fmt.Printf("- %s...\n", s.name)
		if err := s.do(); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return nil
}

func run(name string, args ...string) ([]byte, error) {
	var out, errOut bytes.Buffer
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(name), err, strings.TrimSpace(errOut.String()+out.String()))
	}
	return out.Bytes(), nil
}

// sshdConfig closes password login for the job user alone, so the owner's own
// SSH access does not change.
func sshdConfig(username string) string {
	return "Match User " + username + "\n" +
		"    PasswordAuthentication no\n" +
		"    KbdInteractiveAuthentication no\n"
}

func secureSSH(username string) error {
	if err := os.WriteFile(sshdDropIn, []byte(sshdConfig(username)), 0o644); err != nil {
		return err
	}
	if _, err := run("/usr/sbin/sshd", "-t"); err != nil {
		return errors.Join(err, os.Remove(sshdDropIn))
	}
	return nil
}

func isMounted(path string) (bool, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	b := make([]byte, 0, len(st.Mntonname))
	for _, c := range st.Mntonname {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b) == path, nil
}

func makeVolume(uid, diskGB int) error {
	mounted, err := isMounted(volume)
	if err != nil {
		return err
	}
	if mounted {
		fi, err := os.Stat(volume)
		if err != nil {
			return err
		}
		if int(fi.Sys().(*syscall.Stat_t).Uid) != uid {
			return errors.New("there is already a Jobs volume owned by another user")
		}
		fmt.Println("  already there, left as it is")
		return nil
	}
	if _, err := os.Lstat(volume); err == nil {
		return fmt.Errorf("%s exists but is not a volume", volume)
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return err
	}
	if free := int(st.Bavail * uint64(st.Bsize) / 1e9); free < diskGB+spareGB {
		return fmt.Errorf("only %d GB free; %d GB are needed, to leave %d GB for the owner", free, diskGB+spareGB, spareGB)
	}
	container, err := containerOf("/")
	if err != nil {
		return err
	}
	if err := addVolume(container, "Jobs", diskGB); err != nil {
		return err
	}
	if _, err := run("/usr/sbin/diskutil", "enableOwnership", volume); err != nil {
		return err
	}
	return errors.Join(os.Chown(volume, uid, 20), os.Chmod(volume, 0o700))
}

func containerOf(path string) (string, error) {
	plist, err := run("/usr/sbin/diskutil", "info", "-plist", path)
	if err != nil {
		return "", err
	}
	c := exec.Command("/usr/bin/plutil", "-extract", "APFSContainerReference", "raw", "-")
	c.Stdin = bytes.NewReader(plist)
	out, err := c.Output()
	if err != nil {
		return "", errors.New("the disk is not APFS")
	}
	return strings.TrimSpace(string(out)), nil
}

func addVolume(container, name string, gb int) error {
	_, err := run("/usr/sbin/diskutil", "apfs", "addVolume", container, "APFS", name, "-quota", fmt.Sprintf("%dg", gb))
	return err
}

// installOrb downloads OrbStack, checks who signed it and copies it to app.
func installOrb(app, owner string) (err error) {
	if _, err := os.Stat(app); err == nil {
		fmt.Println("  already installed")
		return verifyOrb(app)
	}
	tmp, err := os.MkdirTemp("", "tentacles")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dmg, mount := filepath.Join(tmp, "orb.dmg"), filepath.Join(tmp, "mnt")
	fmt.Println("  downloading, about 470 MB")
	if _, err := run("/usr/bin/curl", "-fsSL", "--proto", "=https", "-o", dmg, orbURL); err != nil {
		return err
	}
	if _, err := run("/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mount, dmg); err != nil {
		return err
	}
	defer func() {
		_, e := run("/usr/bin/hdiutil", "detach", "-force", mount)
		err = errors.Join(err, e)
	}()
	src := filepath.Join(mount, "OrbStack.app")
	if err := verifyOrb(src); err != nil {
		return err
	}
	// A partial copy must never look like an installed app.
	staged := app + ".tentacles"
	if err := os.RemoveAll(staged); err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if _, err := run("/usr/bin/ditto", src, staged); err != nil {
		return err
	}
	// The job user owns it so that OrbStack can update itself.
	if _, err := run("/usr/sbin/chown", "-R", owner+":admin", staged); err != nil {
		return err
	}
	return os.Rename(staged, app)
}

func verifyOrb(app string) error {
	if _, err := run("/usr/bin/codesign", "--verify", "--deep", "--strict", "-R", orbSigner, app); err != nil {
		return fmt.Errorf("the OrbStack signature does not match: %w", err)
	}
	return nil
}
