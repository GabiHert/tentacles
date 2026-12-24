package macs

import (
	"path/filepath"
	"testing"
)

func TestList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c", "macs.json")
	l, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Get(""); err == nil {
		t.Fatal("empty list returned a Mac")
	}
	for alias, host := range map[string]string{"-m": "u@h", "A": "u@h", "ok": "h", "ok2": "-o@h", "ok3": "u@h x"} {
		if l.Add(alias, host) == nil {
			t.Errorf("accepted %q %q", alias, host)
		}
	}
	if err := l.Add("office", "u@office.local"); err != nil {
		t.Fatal(err)
	}
	if err := l.Add("bedroom", "u@bedroom.local"); err != nil {
		t.Fatal(err)
	}
	if err := l.Save(path); err != nil {
		t.Fatal(err)
	}
	if l, err = Load(path); err != nil {
		t.Fatal(err)
	}
	want := func(alias, host string) {
		t.Helper()
		if h, err := l.Get(alias); err != nil || string(h) != host {
			t.Fatalf("%q: got %q, %v", alias, h, err)
		}
	}
	want("", "u@office.local")
	want("bedroom", "u@bedroom.local")
	if _, err := l.Get("missing"); err == nil {
		t.Fatal("unknown alias accepted")
	}
	if err := l.Remove("office"); err != nil {
		t.Fatal(err)
	}
	want("", "u@bedroom.local")
}
