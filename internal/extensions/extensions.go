// Package extensions finds the scripts that add software to a borrowed Mac.
//
// An extension is a shell file with two functions: check, which succeeds when
// the software works, and install. One that runs containers also has
// containers, which prints the absolute path of a docker-compatible command and
// starts nothing. tentacles itself installs no software, so
// anything a job needs beyond macOS comes from one of these.
package extensions

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"tentacles/internal/home"
)

//go:embed builtin/*.sh
var builtin embed.FS

type Extension struct {
	Name        string
	Description string
	Script      string
	Own         bool // from the user's folder, not built in
	Containers  bool // it has containers()
}

var (
	validName    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	validSetting = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	description  = regexp.MustCompile(`(?m)^# description: *(.+)$`)
	hasCheck     = regexp.MustCompile(`(?m)^check\(\)`)
	hasInstall   = regexp.MustCompile(`(?m)^install\(\)`)
	hasBoxes     = regexp.MustCompile(`(?m)^containers\(\)`)
)

const template = `# description: What this adds

# Runs on the borrowed Mac, as the job user. Succeeds when it works.
check() {
	command -v my-tool >/dev/null
}

# Runs when check fails. It may use sudo, which asks for the password.
install() {
	echo "replace this with the installation" >&2
	return 1
}
`

// Dir is where the user's own extensions live.
func Dir() (string, error) {
	dir, err := home.Dir()
	return filepath.Join(dir, ".config", "tentacles", "extensions"), err
}

// List returns every extension by name. The user's own wins over a built-in
// one of the same name.
func List(dir string) ([]Extension, error) {
	byName := map[string]Extension{}
	sub, err := fs.Sub(builtin, "builtin")
	if err != nil {
		return nil, err
	}
	for _, src := range []struct {
		fs  fs.FS
		own bool
	}{{sub, false}, {os.DirFS(dir), true}} {
		files, err := fs.Glob(src.fs, "*.sh")
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			b, err := fs.ReadFile(src.fs, f)
			if err != nil {
				return nil, err
			}
			e, err := parse(strings.TrimSuffix(f, ".sh"), string(b))
			if err != nil {
				return nil, err
			}
			e.Own = src.own
			byName[e.Name] = e
		}
	}
	var out []Extension
	for _, e := range byName {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Extension) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func parse(name, script string) (Extension, error) {
	e := Extension{Name: name, Script: script, Containers: hasBoxes.MatchString(script)}
	if !validName.MatchString(name) {
		return e, fmt.Errorf("extension %q: use lowercase letters, digits and - in the file name", name)
	}
	if !hasCheck.MatchString(script) || !hasInstall.MatchString(script) {
		return e, fmt.Errorf("extension %s: it needs the functions check() and install()", name)
	}
	if m := description.FindStringSubmatch(script); m != nil {
		e.Description = m[1]
	}
	return e, nil
}

// Choose splits arguments into extensions and SETTING=value pairs.
func Choose(dir string, args []string) (chosen []Extension, settings [][2]string, err error) {
	all, err := List(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range args {
		if k, v, ok := strings.Cut(a, "="); ok {
			if !validSetting.MatchString(k) {
				return nil, nil, fmt.Errorf("invalid setting: %q (use NAME=value)", a)
			}
			settings = append(settings, [2]string{k, v})
			continue
		}
		i := slices.IndexFunc(all, func(e Extension) bool { return e.Name == a })
		if i < 0 {
			return nil, nil, fmt.Errorf("unknown extension: %s (see: tentacles extensions)", a)
		}
		chosen = append(chosen, all[i])
	}
	return chosen, settings, nil
}

// Create writes a new extension for the user to fill in.
func Create(dir, name string) (string, error) {
	if !validName.MatchString(name) {
		return "", errors.New("use lowercase letters, digits and - in the name")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, name+".sh")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(template)
	return p, errors.Join(err, f.Close())
}
