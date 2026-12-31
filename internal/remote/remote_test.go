package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestQuoteSurvivesTheShell(t *testing.T) {
	for _, s := range []string{"a b", "it's", `$HOME "x" \ ;rm`, "", "é\n2"} {
		out, err := exec.Command("/bin/zsh", "-c", "printf %s "+Quote(s)).Output()
		if err != nil || string(out) != s {
			t.Errorf("%q became %q (%v)", s, out, err)
		}
	}
}

func TestProjectName(t *testing.T) {
	for in, want := range map[string]string{"/x/Meu Projeto": "meu-projeto", "/x/api_v2.1": "api_v2.1", "/x/.dots": "dots", "/x/$(id)": "id"} {
		if got, err := ProjectName(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
	if _, err := ProjectName("/x/日本"); err == nil {
		t.Error("empty name accepted")
	}
}

func TestJobQuotesUserInput(t *testing.T) {
	if s := job("start", "p", "sh", "-c", "a && b; $(id)"); !strings.HasSuffix(s, ` job start 'p' 'sh' '-c' 'a && b; $(id)'`) {
		t.Fatal(s)
	}
}

func TestPullRejectsOutsidePaths(t *testing.T) {
	for _, p := range []string{"", ".", "../x", "/etc/passwd", "a/../..", "a;id"} {
		if (Client{Host: "u@h", Dir: t.TempDir()}).Pull(t.Context(), p) == nil {
			t.Errorf("%q accepted", p)
		}
	}
}

func TestUpload(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write := func(root string, files ...string) {
		for _, f := range files {
			p := filepath.Join(root, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("*.tmp\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(src, "ok", "sub/.gitignore", "sub/a.tmp", "sub/b", ".env.local", "dist/local", "x.log", "keep.log", "node_modules/m")
	write(dst, "old", "dist/checkpoint", "node_modules/remote")
	if err := os.WriteFile(filepath.Join(src, ".gitignore"), []byte("# c\ndist/\n*.log\n!keep.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", src, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	args, err := uploadArgs(t.Context(), src, dst+"/", route{})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("rsync", args...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got []string
	filepath.WalkDir(dst, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dst, p)
			got = append(got, rel)
		}
		return err
	})
	sort.Strings(got)
	want := ".gitignore dist/checkpoint keep.log node_modules/remote ok sub/.gitignore sub/b"
	if s := strings.Join(got, " "); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
}

func TestProjectDirRefusesHomeAndAbove(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(home, "p")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"", ".", "/", home, home + "/", filepath.Dir(home), project + "/missing"} {
		if _, err := (Client{Dir: d}).projectDir(); err == nil {
			t.Errorf("%q accepted", d)
		}
	}
	if got, err := (Client{Dir: project + "/"}).projectDir(); err != nil || got != project {
		t.Fatal(got, err)
	}
}

func TestExtendAndCheck(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".tentacles", "extensions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sh := func(script string) (string, error) {
		c := exec.Command("/bin/sh", "-c", script)
		c.Env = append(os.Environ(), "HOME="+home)
		out, err := c.CombinedOutput()
		return string(out), err
	}
	extend := func(name, body string, settings ...[2]string) (string, error) {
		if err := os.WriteFile(filepath.Join(dir, name+".new"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return sh(extendScript(name, settings))
	}
	const good = `check() { [ -e "$HOME/good" ]; }
install() { echo "size $SIZE"; touch "$HOME/good"; }`
	if out, err := extend("good", good, [2]string{"SIZE", "it's 4"}); err != nil || out != "size it's 4\ninstalled\n" {
		t.Fatal(out, err)
	}
	if out, err := extend("good", good); err != nil || out != "already working\n" {
		t.Fatal(out, err)
	}
	for name, body := range map[string]string{
		"useless": "check() { false; }\ninstall() { true; }",
		"failing": "check() { false; }\ninstall() { false; touch \"$HOME/went-on\"; }",
	} {
		if out, err := extend(name, body); err == nil {
			t.Errorf("%s: %s", name, out)
		}
		if _, err := os.Stat(filepath.Join(dir, name+".sh")); err == nil {
			t.Errorf("%s was kept", name)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "went-on")); err == nil {
		t.Error("install went on after a failure")
	}
	if out, err := sh(checkScript); err != nil || out != "ok      good\n" {
		t.Fatal(out, err)
	}
	os.Remove(filepath.Join(home, "good"))
	if out, err := sh(checkScript); err == nil || out != "FAILED  good\n" {
		t.Fatal(out, err)
	}
}
