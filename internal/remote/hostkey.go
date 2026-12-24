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
	"slices"
	"strings"

	homedir "tentacles/internal/home"
)

type KeyState string

const (
	KeyNew     KeyState = "new"     // never seen
	KeyTrusted KeyState = "trusted" // the one this Mac knows
	KeyChanged KeyState = "changed" // not the one this Mac knows
)

// kinds are the keys a Mac may be known by. One reached long ago may be known
// by its RSA or ECDSA key only.
const kinds = "ed25519,ecdsa,rsa"

// rank orders the kinds as they are preferred; -1 is a kind of no use here.
func rank(kind string) int {
	switch {
	case kind == "ssh-ed25519":
		return 0
	case strings.HasPrefix(kind, "ecdsa-sha2-"):
		return 1
	case kind == "ssh-rsa":
		return 2
	}
	return -1
}

type publicKey struct{ kind, blob string }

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
	out, scanErr := exec.CommandContext(ctx, "ssh-keyscan", "-T", "5", "-t", kinds, addr).Output()
	var shown []publicKey
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") && rank(f[1]) >= 0 {
			shown = append(shown, publicKey{f[1], f[2]})
		}
	}
	if len(shown) == 0 {
		detail := ""
		if scanErr != nil {
			detail = scanErr.Error()
		}
		return Key{}, failure(ErrNoAnswer, detail)
	}
	slices.SortStableFunc(shown, func(a, b publicKey) int { return rank(a.kind) - rank(b.kind) })
	state, k, err := known(ctx, addr, shown)
	if err != nil {
		return Key{}, err
	}
	print, err := fingerprint(k.blob)
	if err != nil {
		return Key{}, err
	}
	return Key{Address: addr, Line: addr + " " + k.kind + " " + k.blob, Fingerprint: print, State: state}, nil
}

// known compares the keys a Mac shows, best first, with the ones this Mac has
// for that address. It also returns the one the answer is about.
func known(ctx context.Context, addr string, shown []publicKey) (KeyState, publicKey, error) {
	best := shown[0]
	dir, err := sshDir()
	if err != nil {
		return "", best, err
	}
	path := filepath.Join(dir, "known_hosts")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return KeyNew, best, nil
	}
	out, err := exec.CommandContext(ctx, "ssh-keygen", "-F", addr, "-f", path).Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1: not found
		return "", best, fmt.Errorf("ssh-keygen: %w", err)
	}
	had, revoked := map[publicKey]bool{}, map[publicKey]bool{}
	hadKind := map[string]bool{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		switch {
		case len(f) > 3 && f[0] == "@revoked":
			revoked[publicKey{f[2], f[3]}] = true
		case len(f) >= 3 && !strings.HasPrefix(f[0], "#") && rank(f[1]) >= 0:
			had[publicKey{f[1], f[2]}], hadKind[f[1]] = true, true
		}
	}
	var match *publicKey
	for _, k := range shown {
		// One known kind that no longer matches is enough, whatever the others say.
		if revoked[k] || hadKind[k.kind] && !had[k] {
			return KeyChanged, k, nil
		}
		if had[k] && match == nil {
			match = &k
		}
	}
	switch {
	case match != nil:
		return KeyTrusted, *match, nil
	case len(had) > 0: // it no longer shows any kind this Mac knows it by
		return KeyChanged, best, nil
	}
	return KeyNew, best, nil
}

// Trust writes exactly the key that was shown to the known hosts. It never
// replaces one: a changed key stays refused.
func Trust(k Key) error {
	f := strings.Fields(k.Line)
	if len(f) != 3 || f[0] != k.Address || !validAddress.MatchString(k.Address) || rank(f[1]) < 0 || k.Line != strings.Join(f, " ") {
		return errors.New("invalid host key")
	}
	if print, err := fingerprint(f[2]); err != nil || print != k.Fingerprint {
		return errors.New("the key does not match the fingerprint that was shown")
	}
	state, _, err := known(context.Background(), k.Address, []publicKey{{f[1], f[2]}})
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
