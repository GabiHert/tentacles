// Package install sets the daemon up as a LaunchDaemon and removes it.
package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tentacles/internal/daemon"
	"tentacles/internal/policy"
)

const (
	Label     = "local.tentacles.daemon"
	Binary    = "/usr/local/bin/tentacles"
	StatePath = "/var/db/tentacles/state.json"
	LogPath   = "/var/log/tentacles.log"
	plistPath = "/Library/LaunchDaemons/" + Label + ".plist"
	service   = "system/" + Label
)

var validUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func plist(username string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + Label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + Binary + `</string>
		<string>daemon</string>
		<string>--user</string>
		<string>` + username + `</string>
	</array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ThrottleInterval</key><integer>2</integer>
	<key>StandardErrorPath</key><string>` + LogPath + `</string>
</dict>
</plist>
`
}

// Install copies the running binary into place and starts the daemon in
// maintenance, so installing with the lid open does not kill the session.
func Install(username string) error {
	if os.Geteuid() != 0 {
		return errors.New("rode com sudo")
	}
	if !validUser.MatchString(username) {
		return fmt.Errorf("usuário inválido: %q", username)
	}
	u, err := user.Lookup(username)
	if err != nil {
		return err
	}
	if u.Uid == "0" {
		return errors.New("o usuário dos jobs não pode ser o root")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(Binary), 0o755); err != nil {
		return err
	}
	if self != Binary {
		if err := copyFile(self, Binary, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(plistPath, []byte(plist(username)), 0o644); err != nil {
		return err
	}
	if err := bootout(); err != nil {
		return err
	}
	if err := daemon.SaveMaintenance(StatePath, time.Now().Add(policy.MaxMaintenance)); err != nil {
		return err
	}
	return launchctl("bootstrap", "system", plistPath)
}

// Uninstall stops the daemon first, then gives sleep back to macOS.
func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("rode com sudo")
	}
	if err := bootout(); err != nil {
		return err
	}
	errs := []error{(daemon.Mac{}).SetSleepDisabled(false)}
	for _, p := range []string{plistPath, StatePath, "/var/run/tentacles.sock", Binary} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// bootout stops the service and waits until launchd has forgotten it.
func bootout() error {
	loaded := func() bool {
		return exec.Command("/bin/launchctl", "print", service).Run() == nil
	}
	if !loaded() {
		return nil
	}
	err := launchctl("bootout", service)
	for range 50 {
		if !loaded() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.Join(errors.New("o daemon antigo não parou"), err)
}

func launchctl(args ...string) error {
	out, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// copyFile replaces dst atomically: the daemon may be running from it.
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Chmod(mode), out.Close()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
