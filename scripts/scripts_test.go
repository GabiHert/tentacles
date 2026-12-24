// Package scripts_test runs the install and release scripts against folders and
// fake commands: nothing is downloaded, tagged, pushed or published.
package scripts_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const asset = "tentacles-darwin-arm64"

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func run(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func sumLine(name, body string) string {
	return fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(body)), name)
}

// release is what build-release.sh leaves: the zip, the command and one
// SHA256SUMS with both.
func TestInstallScript(t *testing.T) {
	command := "#!/bin/sh\necho v9.9.9\n"
	zipLine := sumLine("Tentacles-v9.9.9-darwin-arm64.zip", "zip")
	for name, c := range map[string]struct {
		sums string
		ok   bool
	}{
		"good":        {zipLine + sumLine(asset, command), true},
		"bad sum":     {zipLine + sumLine(asset, "other"), false},
		"not listed":  {zipLine, false},
		"old release": {sumLine(asset, command), true},
	} {
		t.Run(name, func(t *testing.T) {
			release, bin, dir, home := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			write(t, filepath.Join(release, asset), command, 0o755)
			write(t, filepath.Join(release, "SHA256SUMS"), c.sums, 0o644)
			// curl -fsSL --proto =https -o <file> <url>
			write(t, filepath.Join(bin, "curl"), "#!/bin/sh\nwhile [ $1 != -o ]; do shift; done\ncp \"$RELEASE/${3##*/}\" \"$2\"\n", 0o755)
			env := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "TENTACLES_HOME=" + home, "TENTACLES_DIR=" + dir, "RELEASE=" + release}
			out, err := run("..", env, "/bin/sh", "install.sh")
			got, _ := os.ReadFile(filepath.Join(dir, "tentacles"))
			if c.ok && (err != nil || string(got) != command || !strings.Contains(out, "v9.9.9")) {
				t.Fatalf("%v\n%s", err, out)
			}
			if !c.ok && (err == nil || got != nil) {
				t.Fatalf("installed an unchecked file:\n%s", out)
			}
		})
	}
}

// releaseRepo is a copy of the release scripts in a repository of its own, with
// a local origin. The fake git refuses to tag or push, and the fake build
// stands in for build-release.sh.
func releaseRepo(t *testing.T, changelog, build string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	dir, bin, origin := filepath.Join(root, "repo"), filepath.Join(root, "bin"), filepath.Join(root, "origin.git")
	for _, f := range []string{"release.conf", "scripts/release.sh", "scripts/changelog.sh"} {
		write(t, filepath.Join(dir, f), repoFile(t, f), 0o755)
	}
	conf := filepath.Join(dir, "release.conf")
	write(t, conf, repoFile(t, "release.conf")+"TEST_CMD='touch ../tested'\n", 0o644)
	write(t, filepath.Join(dir, "scripts", "build-release.sh"), build, 0o755)
	write(t, filepath.Join(dir, "CHANGELOG.md"), changelog, 0o644)
	write(t, filepath.Join(bin, "gh"), "#!/bin/sh\n[ \"$1 $2\" = 'auth token' ] && { echo fake; exit 0; }\nexit 1\n", 0o755)
	write(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$1 $2\" in 'tag -a'|'push '*) echo \"fake git: refused $1\"; exit 7 ;; esac\nexec /usr/bin/git \"$@\"\n", 0o755)
	env := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + root, "TENTACLES_HOME=" + root,
		"GIT_AUTHOR_NAME=jobs", "GIT_AUTHOR_EMAIL=jobs@localhost", "GIT_COMMITTER_NAME=jobs", "GIT_COMMITTER_EMAIL=jobs@localhost"}
	for _, args := range [][]string{
		{"init", "-q", "--bare", "-b", "main", origin},
		{"init", "-q", "-b", "main"},
		{"add", "."},
		{"commit", "-q", "-m", "start"},
		{"remote", "add", "origin", origin},
		{"push", "-q", "origin", "main"},
	} {
		at := dir
		if args[len(args)-1] == origin && args[0] == "init" {
			at = root
		}
		if out, err := run(at, env, "/usr/bin/git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir, env
}

const unreleased = "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- A menu bar app.\n"

func TestReleaseStopsBeforeTheTag(t *testing.T) {
	built := "#!/bin/sh\necho \"$1\" > ../built\n"
	for name, c := range map[string]struct {
		changelog, build, want string
		prepare                []string
		promoted               bool
	}{
		"wrong branch": {unreleased, built, "switch to main first", []string{"git", "switch", "-q", "-c", "other"}, false},
		"dirty":        {unreleased, built, "commit or stash", []string{"touch", "new-file"}, false},
		"no notes":     {"# Changelog\n\n## [Unreleased]\n", built, "not ready", nil, false},
		"build fails":  {unreleased, "#!/bin/sh\nexit 1\n", "testing", nil, false},
		"all passes":   {unreleased, built, "fake git: refused tag", nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := releaseRepo(t, c.changelog, c.build)
			if c.prepare != nil {
				if out, err := run(dir, env, c.prepare[0], c.prepare[1:]...); err != nil {
					t.Fatal(err, out)
				}
			}
			out, err := run(dir, env, "/bin/bash", "scripts/release.sh", "v0.5.0")
			if err == nil || !strings.Contains(out, c.want) {
				t.Fatalf("err %v\n%s", err, out)
			}
			log, _ := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
			if got := strings.Contains(string(log), "## [0.5.0] - "); got != c.promoted {
				t.Errorf("promoted = %t\n%s", got, log)
			}
			if tags, _ := run(dir, env, "/usr/bin/git", "tag"); tags != "" {
				t.Errorf("tags: %s", tags)
			}
		})
	}
}

func TestChangelogIsReadyToRelease(t *testing.T) {
	out, err := run("..", []string{"PATH=/usr/bin:/bin"}, "/bin/bash", "scripts/changelog.sh", "check", "v0.5.0")
	if err != nil {
		t.Fatal(out)
	}
}

var (
	removal   = regexp.MustCompile(`(?:^|[\s;&|({'"])rm\s`)
	endOfRm   = regexp.MustCompile(`;|&&|\|\||\||\s#`)
	expansion = regexp.MustCompile(`\$(\{[A-Za-z0-9_]+:\?[^}]*\})?`)
)

// unguarded reports an rm on a line that expands a variable without ${name:?},
// which would delete something else if the variable were empty.
func unguarded(line string) bool {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return false
	}
	for _, at := range removal.FindAllStringIndex(line, -1) {
		args := line[at[1]:]
		if end := endOfRm.FindStringIndex(args); end != nil {
			args = args[:end[0]]
		}
		for _, x := range expansion.FindAllString(args, -1) {
			if x == "$" {
				return true
			}
		}
	}
	return false
}

func TestUnguardedRm(t *testing.T) {
	for line, want := range map[string]bool{
		`rm -rf "$tmp"`:                      true,
		`trap 'rm -rf "$tmp"' EXIT`:          true,
		`rm -f "$OUT/$zip_name"`:             true,
		`rm -rf "${staged}"`:                 true,
		`rm -rf "${a:?}" "$b"`:               true,
		"\trm -rf $(PARTS)":                  true,
		`x && rm -rf "${a:-/}"`:              true,
		`rm -rf "${staged:?}"`:               false,
		`trap 'rm -rf "${tmp:?}"' EXIT`:      false,
		`rm -f "${OUT:?}/${zip:?}"; echo $x`: false,
		`rm -rf dist && mkdir "$d"`:          false,
		`docker run --rm hello "$x"`:         false,
		`# rm -rf "$tmp" would be a mistake`: false,
	} {
		if unguarded(line) != want {
			t.Errorf("%q: want %t", line, want)
		}
	}
}

func TestNoScriptRemovesAnUnguardedPath(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".sh") && d.Name() != "Makefile" {
			return nil
		}
		b, err := os.ReadFile(path)
		for i, line := range strings.Split(string(b), "\n") {
			if unguarded(line) {
				t.Errorf("%s:%d: %s", path, i+1, strings.TrimSpace(line))
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
