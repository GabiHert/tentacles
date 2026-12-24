// Package prepare turns a Mac into one that takes jobs. It runs there, as
// root, and every step can be repeated safely. It installs nothing but the
// daemon: other software comes from extensions.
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

	"tentacles/internal/install"
)

const sshdDropIn = "/etc/ssh/sshd_config.d/050-tentacles.conf"

func Run(username string) error {
	if os.Geteuid() != 0 {
		return errors.New("run it with sudo")
	}
	if runtime.GOARCH != "arm64" {
		return errors.New("this needs a Mac with Apple Silicon")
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
