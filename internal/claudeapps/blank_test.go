package claudeapps

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A program that saves in place leaves the file blank for a moment.
func TestAConfigCaughtBeingSavedIsReadAgain(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), "", 0o600)
	done := make(chan error)
	go func() {
		time.Sleep(100 * time.Millisecond)
		done <- os.WriteFile(a.ConfigPath(), []byte(`{"mcpServers":{"mine":{}}}`), 0o600)
	}()
	err := a.Connect()
	if werr := <-done; err != nil || werr != nil {
		t.Fatal(err, werr)
	}
	if got := read(t, a.ConfigPath()); !strings.Contains(got, `"mine"`) || !strings.Contains(got, serverName) {
		t.Fatalf("got:\n%s", got)
	}
}

func TestABlankConfigIsCopiedToo(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), "\n", 0o600)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if b := backups(t, a); len(b) != 1 || read(t, b[0]) != "\n" {
		t.Fatalf("backups = %v", b)
	}
}

// A busy writer needs a moment to finish, so the tries are spread out.
func TestTheTriesWaitForTheWriter(t *testing.T) {
	a, _ := setup(t)
	write(t, a.ConfigPath(), `{}`, 0o600)
	calls := 0
	start := time.Now()
	err := a.change(func(s *object) error {
		calls++
		write(t, a.ConfigPath(), `{"n":`+strings.Repeat("1", calls)+`}`, 0o600)
		s.set(serverName, []byte(`{}`))
		return nil
	})
	if took := time.Since(start); err == nil || calls != 5 || took < 400*time.Millisecond {
		t.Fatalf("err %v, %d tries in %s", err, calls, took)
	}
}
