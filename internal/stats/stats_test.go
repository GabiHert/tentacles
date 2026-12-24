package stats

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPercent(t *testing.T) {
	a := Ticks{User: 100, System: 100, Idle: 100, Nice: 100}
	b := Ticks{User: 130, System: 120, Idle: 150, Nice: 100}
	if got := Percent(a, b); got != 50 {
		t.Fatal(got)
	}
	if got := Percent(a, a); got != 0 {
		t.Fatal("no time passed", got)
	}
	// The kernel counts in 32 bits and wraps.
	if got := Percent(Ticks{User: 1<<32 - 10, Idle: 1<<32 - 10}, Ticks{User: 20, Idle: 0}); got != 75 {
		t.Fatal(got)
	}
}

// fake feeds a sampler with made up readings.
func fake(t *testing.T) (*Sampler, *time.Time, *Ticks) {
	now := time.Unix(1_800_000_000, 0)
	ticks := Ticks{}
	s := New(t.TempDir())
	s.now = func() time.Time { return now }
	s.wait = func() { ticks.User += 25; ticks.Idle += 75 }
	s.ticks = func() (Ticks, error) { return ticks, nil }
	s.memory = func() (int64, int64, error) { return 2 << 30, 8 << 30, nil }
	s.uptime = func() (time.Duration, error) { return 90 * time.Minute, nil }
	return s, &now, &ticks
}

func TestSample(t *testing.T) {
	s, _, ticks := fake(t)
	got, err := s.Sample()
	if err != nil {
		t.Fatal(err)
	}
	if got.CPUPercent != 25 || got.MemoryUsed != 2<<30 || got.MemoryTotal != 8<<30 || got.UptimeSeconds != 5400 || got.Cores < 1 || got.DiskTotal <= 0 {
		t.Fatalf("%+v", got)
	}
	if len(got.CPUHistory) != 1 || got.CPUHistory[0] != 25 || len(got.MemoryHistory) != 1 || got.MemoryHistory[0] != 25 {
		t.Fatal(got.CPUHistory, got.MemoryHistory)
	}
	// Later readings compare with the one before.
	ticks.User += 80
	ticks.Idle += 20
	if got, _ = s.Sample(); got.CPUPercent != 80 {
		t.Fatal(got.CPUPercent)
	}
}

func TestHistoryKeepsTwentyPointsHalfAMinuteApart(t *testing.T) {
	s, now, ticks := fake(t)
	first, _ := s.Sample()
	// Five seconds apart: a point only every 30 s, over all of those 30 s.
	for i := range 6 {
		*now = now.Add(5 * time.Second)
		if i < 3 {
			ticks.User += 100
		} else {
			ticks.Idle += 100
		}
		got, _ := s.Sample()
		if want := 1 + (i+1)/6; len(got.CPUHistory) != want {
			t.Fatal(i, got.CPUHistory)
		}
		if i == 5 && got.CPUHistory[1] != 50 {
			t.Fatal(got.CPUHistory)
		}
	}
	last := first
	for i := range 40 {
		*now = now.Add(30 * time.Second)
		ticks.User += uint32(i)
		ticks.Idle += 100 - uint32(i)
		last, _ = s.Sample()
	}
	if len(last.CPUHistory) != 20 || len(last.MemoryHistory) != 20 || last.CPUHistory[0] != 20 || last.CPUHistory[19] != 39 {
		t.Fatal(last.CPUHistory)
	}
	if len(first.CPUHistory) != 1 || first.CPUHistory[0] != 25 {
		t.Fatal("a sample changed after it was returned", first.CPUHistory)
	}
}

func TestSampleErrors(t *testing.T) {
	s, _, _ := fake(t)
	s.memory = func() (int64, int64, error) { return 0, 0, errors.New("x") }
	if _, err := s.Sample(); err == nil {
		t.Fatal("no error")
	}
}

func put(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestJobDiskCountsFilesWithoutFollowingLinks(t *testing.T) {
	s, now, _ := fake(t)
	outside := filepath.Join(t.TempDir(), "big")
	put(t, outside, 8<<20)
	put(t, filepath.Join(s.Home, ".tentacles", "projects", "p", "a"), 1<<20)
	put(t, filepath.Join(s.Home, ".tentacles", "jobs", "j", "output.log"), 1<<20)
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(s.Home, ".tentacles", "projects", "p", "link")); err != nil {
		t.Fatal(err)
	}
	// A hard link takes no more space.
	if err := os.Link(filepath.Join(s.Home, ".tentacles", "projects", "p", "a"), filepath.Join(s.Home, ".tentacles", "projects", "p", "b")); err != nil {
		t.Fatal(err)
	}
	used := func() int64 {
		t.Helper()
		s.Sample() // starts the walk when it is due
		s.walks.Wait()
		got, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		if got.DiskLimit != 0 {
			t.Fatal(got.DiskLimit)
		}
		return got.DiskUsed
	}
	if got := used(); got < 2<<20 || got > 2<<20+64<<10 {
		t.Fatal(got)
	}
	// Walked again only after 5 minutes.
	put(t, filepath.Join(s.Home, ".tentacles", "projects", "p", "c"), 1<<20)
	*now = now.Add(4 * time.Minute)
	if got := used(); got > 2<<20+64<<10 {
		t.Fatal(got)
	}
	*now = now.Add(time.Minute)
	if got := used(); got < 3<<20 {
		t.Fatal(got)
	}
}

func TestJobDiskDoesNotFollowALinkedFolder(t *testing.T) {
	s, _, _ := fake(t)
	other := t.TempDir()
	put(t, filepath.Join(other, "big"), 4<<20)
	if err := os.Symlink(other, filepath.Join(s.Home, ".tentacles")); err != nil {
		t.Fatal(err)
	}
	s.Sample()
	s.walks.Wait()
	if got, _ := s.Sample(); got.DiskUsed != 0 {
		t.Fatal(got.DiskUsed)
	}
}

func TestJobDiskOnItsOwnVolume(t *testing.T) {
	s, _, _ := fake(t)
	vol := t.TempDir()
	if err := os.MkdirAll(filepath.Join(s.Home, ".tentacles"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(vol, filepath.Join(s.Home, ".tentacles", "projects")); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(vol)
	s.device = func(p string) (int32, error) {
		if p == real {
			return 2, nil
		}
		return 1, nil
	}
	s.volume = func(p string) (int64, int64, error) {
		if p != real {
			t.Error(p)
		}
		return 5 << 30, 20 << 30, nil
	}
	got, err := s.Sample()
	if err != nil || got.DiskUsed != 5<<30 || got.DiskLimit != 20<<30 {
		t.Fatal(got, err)
	}
}

// One real reading on this Mac.
func TestRealRead(t *testing.T) {
	s := New(t.TempDir())
	got, err := s.Sample()
	if err != nil {
		t.Fatal(err)
	}
	if got.CPUPercent < 0 || got.CPUPercent > 100 || got.Cores < 1 || got.MemoryUsed <= 0 || got.MemoryUsed > got.MemoryTotal ||
		got.MemoryTotal < 1<<30 || got.UptimeSeconds <= 0 || got.DiskTotal < 1<<30 {
		t.Fatalf("%+v", got)
	}
	used, limit, err := volume(s.Home)
	if err != nil || used <= 0 || limit < used {
		t.Fatal(used, limit, err)
	}
}

// The walk has a goroutine of its own: a bug there must not end the daemon.
func TestAPanicInTheDiskWalkIsContained(t *testing.T) {
	s, now, _ := fake(t)
	s.size = func(string) int64 { panic("a bug in the walk") }
	s.Sample()
	s.walks.Wait()
	s.size = func(string) int64 { return 7 }
	*now = now.Add(5 * time.Minute)
	s.Sample()
	s.walks.Wait()
	if got, err := s.Sample(); err != nil || got.DiskUsed != 7 {
		t.Fatal(got.DiskUsed, err)
	}
}

// Walking the files drains the battery of a Mac its owner may be using.
func TestNoDiskWalkOnBattery(t *testing.T) {
	s, now, _ := fake(t)
	walks, battery := int64(0), true
	s.size = func(string) int64 { walks++; return walks }
	s.OnBattery = func() bool { return battery }
	used := func() int64 {
		t.Helper()
		s.Sample()
		s.walks.Wait()
		got, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		return got.DiskUsed
	}
	if got := used(); got != 0 {
		t.Fatal("walked on battery", got)
	}
	battery = false
	if got := used(); got != 1 {
		t.Fatal("not walked on the charger", got)
	}
	battery = true
	*now = now.Add(time.Hour)
	if got := used(); got != 1 {
		t.Fatal("the last value is not kept", got)
	}
	battery = false
	if got := used(); got != 2 {
		t.Fatal(got)
	}
}
