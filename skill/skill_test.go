package skill

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, path, body string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != body {
		t.Errorf("%s holds %q (%v), want %q", path, b, err, body)
	}
}

func TestInstallKeepsADifferentFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "skills", "tentacles", "SKILL.md")
	for _, body := range []string{"v1", "v1", "v2"} {
		if err := Install(p, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	is(t, p, "v2")
	is(t, p+".bak", "v1")
}

func TestRemoveNeverDeletesADifferentFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tentacles", "SKILL.md")
	write(t, p, "the person's own")
	write(t, p+".bak", "an older copy")
	if err := Remove(p, []byte("ours")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p); err == nil {
		t.Error("SKILL.md is still there")
	}
	is(t, p+".bak", "an older copy")
	is(t, p+".bak.2", "the person's own")
}

func TestRemoveLeavesALinkedFolder(t *testing.T) {
	for body, kept := range map[string]bool{"ours": false, "mine": true} {
		root := t.TempDir()
		repo, dir := filepath.Join(root, "repo"), filepath.Join(root, "tentacles")
		write(t, filepath.Join(repo, "SKILL.md"), body)
		if err := os.Symlink(repo, dir); err != nil {
			t.Fatal(err)
		}
		if err := Remove(filepath.Join(dir, "SKILL.md"), []byte("ours")); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Lstat(dir)
		if kept {
			// A file of the person's is set aside, and the link stays.
			if err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Fatal("the link to the folder is gone")
			}
			is(t, filepath.Join(repo, "SKILL.md.bak"), body)
		} else {
			// Ours, in a linked folder: only the link goes.
			if err == nil {
				t.Error("the link is still there")
			}
			is(t, filepath.Join(repo, "SKILL.md"), body)
		}
	}
}

// A linked SKILL.md is the person's arrangement: what it points to stays.
func TestALinkedFileKeepsItsTarget(t *testing.T) {
	root := t.TempDir()
	target, p := filepath.Join(root, "mine.md"), filepath.Join(root, "tentacles", "SKILL.md")
	write(t, target, "mine")
	link := func() {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	link()
	if err := Remove(p, []byte("ours")); err != nil {
		t.Fatal(err)
	}
	is(t, target, "mine")
	is(t, p+".bak", "mine")

	link()
	if err := Install(p, []byte("ours")); err != nil {
		t.Fatal(err)
	}
	is(t, target, "mine")
	is(t, p, "ours")
	is(t, p+".bak.2", "mine")
}
