package extensions

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBuiltinsAreValid(t *testing.T) {
	all, err := List(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(all) != 3 {
		t.Fatal(all, err)
	}
	for _, e := range all {
		if e.Description == "" || e.Own {
			t.Errorf("%s: %+v", e.Name, e)
		}
		c := exec.Command("/bin/sh", "-n", "-c", e.Script)
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("%s: %s", e.Name, out)
		}
	}
}

func TestOwnExtensions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	for _, name := range []string{"orbstack", "node"} {
		if _, err := Create(dir, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Create(dir, "node"); err == nil {
		t.Fatal("overwrote an extension")
	}
	if _, err := Create(dir, "../x"); err == nil {
		t.Fatal("accepted a path")
	}
	got, settings, err := Choose(dir, []string{"orbstack", "SIZE=a=b c", "node"})
	if err != nil || len(got) != 2 || !got[0].Own || got[1].Name != "node" || settings[0] != [2]string{"SIZE", "a=b c"} {
		t.Fatal(got, settings, err)
	}
	for _, bad := range []string{"nope", "size=1", "A;id=1"} {
		if _, _, err := Choose(dir, []string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.sh"), []byte("echo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := List(dir); err == nil {
		t.Fatal("accepted a file with no functions")
	}
}
