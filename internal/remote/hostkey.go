package remote

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	homedir "tentacles/internal/home"
)

type KeyState string

const (
	KeyNew     KeyState = "new"     // never seen
	KeyTrusted KeyState = "trusted" // the one this Mac knows
	KeyChanged KeyState = "changed" // not the one this Mac knows
)

const ed25519 = "ssh-ed25519"

// Key is what a Mac shows to prove which one it is.
type Key struct {
	Address     string
	Line        string // as known_hosts holds it
	Fingerprint string // SHA256:…, as ssh shows it
	State       KeyState
}

var validAddress = regexp.MustCompile(`^[a-z0-9_][a-z0-9_.:%-]*$`)

func fingerprint(blob string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(blob)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), nil
}

func sshDir() (string, error) {
	dir, err := homedir.Dir()
	return filepath.Join(dir, ".ssh"), err
}

// HostKey asks a Mac for its key and compares it with the one known here. It
// trusts nothing: that is Trust, after a person saw the fingerprint.
func HostKey(ctx context.Context, host Host) (Key, error) {
	user, addr, ok := strings.Cut(string(host), "@")
	addr = strings.ToLower(addr) // known_hosts holds names in lower case
	if !ok || user == "" || !validAddress.MatchString(addr) {
		return Key{}, fmt.Errorf("invalid address: %q (use user@mac.local)", host)
	}
	// It exits with an error or in silence when nothing answers.
	out, scanErr := exec.CommandContext(ctx, "ssh-keyscan", "-T", "5", "-t", "ed25519", addr).Output()
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 3 || strings.HasPrefix(f[0], "#") || f[1] != ed25519 {
			continue
		}
		print, err := fingerprint(f[2])
		if err != nil {
			return Key{}, err
		}
		state, err := known(ctx, addr, f[2])
		return Key{Address: addr, Line: addr + " " + ed25519 + " " + f[2], Fingerprint: print, State: state}, err
	}
	detail := ""
	if scanErr != nil {
		detail = scanErr.Error()
	}
	return Key{}, failure(ErrNoAnswer, detail)
}

// known compares a key with the ones this Mac has for that address.
func known(ctx context.Context, addr, blob string) (KeyState, error) {
	dir, err := sshDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "known_hosts")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return KeyNew, nil
	}
	out, err := exec.CommandContext(ctx, "ssh-keygen", "-F", addr, "-f", path).Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1: not found
		return "", fmt.Errorf("ssh-keygen: %w", err)
	}
	state := KeyNew
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "@revoked" {
			if len(f) > 3 && f[3] == blob {
				return KeyChanged, nil
			}
			continue
		}
		if len(f) < 3 || strings.HasPrefix(f[0], "#") || f[1] != ed25519 {
			continue
		}
		if f[2] == blob {
			return KeyTrusted, nil
		}
		state = KeyChanged
	}
	return state, nil
}

// Trust writes exactly the key that was shown to the known hosts. It never
// replaces one: a changed key stays refused.
func Trust(k Key) error {
	f := strings.Fields(k.Line)
	if len(f) != 3 || f[0] != k.Address || !validAddress.MatchString(k.Address) || f[1] != ed25519 || k.Line != strings.Join(f, " ") {
		return errors.New("invalid host key")
	}
	if print, err := fingerprint(f[2]); err != nil || print != k.Fingerprint {
		return errors.New("the key does not match the fingerprint that was shown")
	}
	state, err := known(context.Background(), k.Address, f[2])
	if err != nil {
		return err
	}
	switch state {
	case KeyTrusted:
		return nil
	case KeyChanged:
		return ErrKeyChanged
	}
	dir, err := sshDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "known_hosts")
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	line := k.Line + "\n"
	if len(old) > 0 && old[len(old)-1] != '\n' {
		line = "\n" + line
	}
	w, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = w.WriteString(line)
	return errors.Join(err, w.Close())
}
