package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tentacles/internal/desktop/fakemac"
	"tentacles/internal/macs"
	"tentacles/internal/report"
)

func (r *rig) seenFile() string {
	b, _ := os.ReadFile(filepath.Join(r.home, ".config", "tentacles", "seen.json"))
	return string(b)
}

func TestLastSeenSurvivesARestart(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.Report.Jobs = []report.Job{{Name: "a-1", Project: "a", Command: []string{"make"}, State: "failed", ExitCode: 1,
		Started: time.Now(), Ended: time.Now()}}
	r.add("office", mac)
	r.start()
	r.mode("office", "working")
	r.eventually("written down", func() bool { return strings.Contains(r.seenFile(), "office-mac.local") })
	first := r.seenFile()
	if fi, err := os.Stat(filepath.Join(r.home, ".config", "tentacles", "seen.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal(fi, err)
	}

	// At most one write a minute.
	r.advance(20 * time.Second)
	r.must("refresh", m{}, nil)
	time.Sleep(200 * time.Millisecond)
	if r.seenFile() != first {
		t.Fatal("written again within a minute")
	}
	r.advance(45 * time.Second)
	r.must("refresh", m{}, nil)
	r.eventually("written again", func() bool { return r.seenFile() != first })
	before := *find(r.s.State(), "office").LastSeen
	r.s.Close()

	r.set("office", func(mac *fakemac.Mac) { mac.Down = true })
	r.start()
	got := r.mode("office", "noanswer")
	if got.LastSeen == nil || got.LastSeen.After(before) || before.Sub(*got.LastSeen) > time.Minute {
		t.Fatal(got.LastSeen, before)
	}

	// Answering again is not news: these jobs ended before the app started.
	r.set("office", func(mac *fakemac.Mac) { mac.Down = false })
	r.must("refresh", m{"mac": "office"}, nil)
	time.Sleep(100 * time.Millisecond)
	r.do(func() {
		if len(r.notes) != 0 {
			t.Error("notified:", r.notes)
		}
	})
}

func TestLastSeenIsForgottenWithTheMac(t *testing.T) {
	r := newRig(t)
	r.add("office", pretend())
	r.add("studio", pretend())
	r.start()
	r.mode("office", "working")
	r.mode("studio", "working")
	r.advance(2 * time.Minute)
	r.must("refresh", m{}, nil)
	r.eventually("both", func() bool {
		return strings.Contains(r.seenFile(), "office-mac.local") && strings.Contains(r.seenFile(), "studio-mac.local")
	})
	r.set("office", func(mac *fakemac.Mac) { mac.Down = true })
	r.must("removeMac", m{"mac": "office"}, nil)
	// Added again, it is a Mac that never answered.
	r.list(func(l *macs.List) error { return l.Add("office", "jobs@"+addr("office")) })
	if got := r.mode("office", "noanswer"); got.LastSeen != nil {
		t.Error("remembered:", got.LastSeen)
	}
	r.advance(2 * time.Minute)
	r.eventually("off the file", func() bool { return !strings.Contains(r.seenFile(), "office-mac.local") })
}
