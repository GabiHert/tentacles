package scripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// built runs the real build-release.sh with a fake build, signer and zipper,
// and returns the folder it leaves.
func built(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir, bin := filepath.Join(root, "repo"), filepath.Join(root, "bin")
	for _, f := range []string{"release.conf", "scripts/build-release.sh"} {
		write(t, filepath.Join(dir, f), repoFile(t, f), 0o755)
	}
	write(t, filepath.Join(dir, "scripts", "sign-bundle.sh"), "", 0o755)
	write(t, filepath.Join(dir, "scripts", "check-bundle.sh"), "", 0o755)
	write(t, filepath.Join(dir, "command"), "#!/bin/sh\necho v9.9.9\n", 0o755)
	write(t, filepath.Join(dir, "release.conf"), repoFile(t, "release.conf")+
		"BUILD_CMD='mkdir -p \"$APP_PATH/Contents/MacOS\" && cp command \"$APP_PATH/Contents/MacOS/$COMMAND\"'\n", 0o644)
	write(t, filepath.Join(bin, "plutil"), "#!/bin/sh\n", 0o755)
	write(t, filepath.Join(bin, "codesign"), "#!/bin/sh\n", 0o755)
	// ditto -c -k --keepParent <app> <zip>
	write(t, filepath.Join(bin, "ditto"), "#!/bin/sh\necho zip >\"$5\"\n", 0o755)
	out, err := run(dir, []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + root, "TENTACLES_HOME=" + root}, "/bin/bash", "scripts/build-release.sh", "v9.9.9")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return filepath.Join(dir, "build", "release")
}

func TestReleaseHasFourFiles(t *testing.T) {
	release := built(t)
	entries, err := os.ReadDir(release)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{"SHA256SUMS", "Tentacles-SHA256SUMS", "Tentacles-v9.9.9-darwin-arm64.zip", asset}
	if !slices.Equal(names, want) {
		t.Fatalf("files = %v", names)
	}
	for file, listed := range map[string]string{"SHA256SUMS": asset, "Tentacles-SHA256SUMS": "Tentacles-v9.9.9-darwin-arm64.zip"} {
		b, err := os.ReadFile(filepath.Join(release, file))
		body, _ := os.ReadFile(filepath.Join(release, listed))
		if err != nil || string(b) != sumLine(listed, string(body)) {
			t.Errorf("%s = %q, want only %s", file, b, listed)
		}
	}
}

// Every installer ever published reads the latest release, so each must accept
// the new one.
func TestEarlierInstallersAcceptTheRelease(t *testing.T) {
	release := built(t)
	bin := t.TempDir()
	// curl -fsSL --proto =https -o <file> <url>
	write(t, filepath.Join(bin, "curl"), "#!/bin/sh\nwhile [ $1 != -o ]; do shift; done\ncp \"$RELEASE/${3##*/}\" \"$2\"\n", 0o755)
	// v0.1.0: gh release download -R <repo> -p <asset> -p SHA256SUMS -D <folder>
	write(t, filepath.Join(bin, "gh"), "#!/bin/sh\ncp \"$RELEASE/$6\" \"$RELEASE/$8\" \"${10}\"\n", 0o755)
	for _, tag := range []string{"v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0"} {
		t.Run(tag, func(t *testing.T) {
			script, err := run("..", []string{"PATH=/usr/bin:/bin"}, "/usr/bin/git", "show", tag+":install.sh")
			if err != nil {
				t.Skip("no such tag in this copy")
			}
			home, dir := t.TempDir(), t.TempDir()
			path := filepath.Join(home, "install.sh")
			write(t, path, script, 0o755)
			env := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "TENTACLES_HOME=" + home, "TENTACLES_DIR=" + dir, "RELEASE=" + release}
			out, err := run(home, env, "/bin/sh", path)
			if err != nil || !strings.Contains(out, "v9.9.9") {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}

// Past the tag nothing is put back, so the script says how to finish.
func TestAFailureAfterTheTagSaysHowToFinish(t *testing.T) {
	commands := []string{"git push origin main", "git push origin v0.5.0", "gh release create v0.5.0 build/release/"}
	for name, c := range map[string]struct {
		push string // what the fake git does with a push
		left int    // commands still to run
	}{
		"first push fails":  {"exit 7", 3},
		"second push fails": {"case \"$*\" in *v0.5.0) exit 7 ;; esac; exit 0", 2},
		"publishing fails":  {"exit 0", 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir, env := releaseRepo(t, unreleased, "#!/bin/sh\n")
			// Pretends to tag: no tag is ever made.
			write(t, filepath.Join(dir, "..", "bin", "git"), "#!/bin/sh\ncase \"$1 $2\" in 'tag -a') exit 0 ;; 'push '*) "+c.push+" ;; esac\nexec /usr/bin/git \"$@\"\n", 0o755)
			out, err := run(dir, env, "/bin/bash", "scripts/release.sh", "v0.5.0")
			if err == nil {
				t.Fatalf("passed:\n%s", out)
			}
			for i, command := range commands {
				if got, want := strings.Contains(out, command), i >= len(commands)-c.left; got != want {
					t.Errorf("%q printed = %t\n%s", command, got, out)
				}
			}
			_, notes, ok := strings.Cut(out, "--notes-file ")
			if !ok {
				t.Fatalf("no notes file named:\n%s", out)
			}
			notes, _, _ = strings.Cut(notes, " ")
			if b, err := os.ReadFile(strings.TrimSpace(notes)); err != nil || !strings.Contains(string(b), "A menu bar app.") {
				t.Errorf("the notes are gone: %v", err)
			}
		})
	}
}
