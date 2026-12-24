package remote

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestQuoteSurvivesTheShell(t *testing.T) {
	for _, s := range []string{"a b", "it's", `$HOME "x" \ ;rm`, "", "ação\n2"} {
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

func TestStartScriptQuotesUserInput(t *testing.T) {
	s := startScript("p", "p-1", "x; id", []string{"sh", "-c", "a && b"})
	if !strings.HasSuffix(s, `'x; id' 'sh' '-c' 'a && b'`) {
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
	args, err := uploadArgs(src, dst+"/")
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
	for _, d := range []string{"", ".", "/", home, home + "/", filepath.Dir(home), project + "/nada"} {
		if _, err := (Client{Dir: d}).projectDir(); err == nil {
			t.Errorf("%q accepted", d)
		}
	}
	if got, err := (Client{Dir: project + "/"}).projectDir(); err != nil || got != project {
		t.Fatal(got, err)
	}
}

func TestOrbScriptWritesConfigOnce(t *testing.T) {
	s := orbScript(4)
	s = s[:strings.Index(s, orbBin)] // stop before OrbStack starts
	home := t.TempDir()
	s = strings.ReplaceAll(s, " /Volumes/Jobs/", " "+home+"/")
	run := func() string {
		c := exec.Command("/bin/zsh", "-c", s)
		c.Env = append(os.Environ(), "HOME="+home)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, _ := os.ReadFile(filepath.Join(home, ".orbstack", "vmconfig.json"))
		return string(b)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(run()), &cfg); err != nil || cfg["memory_mib"] != 4096.0 || cfg["data_dir"] != "/Volumes/Jobs/orbstack" {
		t.Fatal(cfg, err)
	}
	os.WriteFile(filepath.Join(home, ".orbstack", "vmconfig.json"), []byte("mine"), 0o600)
	if got := run(); got != "mine" {
		t.Fatalf("overwrote the config: %s", got)
	}
}
