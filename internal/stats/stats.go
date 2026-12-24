// Package stats measures how busy a borrowed Mac is. The daemon samples it
// apart from the watch, so nothing here may be needed to protect the owner.
package stats

import (
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"tentacles/internal/report"
)

const (
	pointEvery = 30 * time.Second
	points     = 20 // 10 minutes
	walkEvery  = 5 * time.Minute
)

// Ticks are how long the cores spent in each state since the Mac started.
type Ticks struct{ User, System, Idle, Nice uint32 }

// Percent is how much of the time between two readings the cores were busy.
func Percent(a, b Ticks) float64 {
	// Subtracting in 32 bits survives the counters wrapping around.
	busy := float64(b.User-a.User) + float64(b.System-a.System) + float64(b.Nice-a.Nice)
	all := busy + float64(b.Idle-a.Idle)
	if all == 0 {
		return 0
	}
	return math.Round(busy/all*1000) / 10
}

// Sampler keeps the history. Sample is not safe to call from two goroutines.
type Sampler struct {
	Home string // the job user's
	// OnBattery, when set, says whether to leave the disk walk for later.
	OnBattery func() bool

	now    func() time.Time
	wait   func() // between the two readings of the first sample
	ticks  func() (Ticks, error)
	memory func() (used, total int64, err error)
	uptime func() (time.Duration, error)
	device func(path string) (int32, error)
	volume func(path string) (used, limit int64, err error)
	size   func(dir string) int64

	prev, point         Ticks
	pointAt             time.Time
	cpuHist, memoryHist []float64

	walks    sync.WaitGroup
	mu       sync.Mutex // guards the walk below
	walking  bool
	walkedAt time.Time
	walked   int64
}

func New(home string) *Sampler {
	return &Sampler{
		Home: home, now: time.Now, wait: func() { time.Sleep(500 * time.Millisecond) },
		ticks: cpuTicks, memory: memory, uptime: uptime, device: device, volume: volume, size: size,
	}
}

func (s *Sampler) Sample() (report.Stats, error) {
	var out report.Stats
	first := s.pointAt.IsZero()
	if first {
		t, err := s.ticks()
		if err != nil {
			return out, err
		}
		s.prev = t
		s.wait()
	}
	cur, err := s.ticks()
	if err != nil {
		return out, err
	}
	used, total, err := s.memory()
	if err != nil {
		return out, err
	}
	up, err := s.uptime()
	if err != nil {
		return out, err
	}
	out = report.Stats{
		CPUPercent: Percent(s.prev, cur), Cores: runtime.NumCPU(),
		MemoryUsed: used, MemoryTotal: total, UptimeSeconds: int64(up.Seconds()),
	}
	s.prev = cur

	now := s.now()
	// A second of slack, so that a ticker that fires early does not skip a point.
	if first || now.Sub(s.pointAt) >= pointEvery-time.Second {
		cpu := out.CPUPercent
		if !first {
			cpu = Percent(s.point, cur)
		}
		s.cpuHist = keep(s.cpuHist, cpu)
		s.memoryHist = keep(s.memoryHist, math.Round(float64(used)/float64(total)*1000)/10)
		s.point, s.pointAt = cur, now
	}
	out.CPUHistory, out.MemoryHistory = slices.Clone(s.cpuHist), slices.Clone(s.memoryHist)

	// The disk figures may be missing: they never hold back the rest.
	out.DiskUsed, out.DiskLimit = s.jobDisk(now)
	var v syscall.Statfs_t
	if syscall.Statfs(s.Home, &v) == nil {
		out.DiskTotal = int64(v.Blocks) * int64(v.Bsize)
	}
	return out, nil
}

func keep(h []float64, v float64) []float64 {
	h = append(h, v)
	return h[max(0, len(h)-points):]
}

// jobDisk is what the jobs use and, when project copies are on a volume of
// their own, how much they may use.
func (s *Sampler) jobDisk(now time.Time) (used, limit int64) {
	dir := filepath.Join(s.Home, ".tentacles")
	if projects, err := filepath.EvalSymlinks(filepath.Join(dir, "projects")); err == nil {
		there, err1 := s.device(projects)
		here, err2 := s.device(s.Home)
		if err1 == nil && err2 == nil && there != here {
			used, limit, err = s.volume(projects)
			if err != nil {
				return 0, 0
			}
			return used, limit
		}
	}
	// Adding up files can take long, so it runs aside and now and then.
	s.mu.Lock()
	defer s.mu.Unlock()
	due := s.walkedAt.IsZero() || now.Sub(s.walkedAt) >= walkEvery
	// On battery it waits, and the last figure stands.
	if !s.walking && due && (s.OnBattery == nil || !s.OnBattery()) {
		s.walking, s.walkedAt = true, now
		s.walks.Go(func() { s.walk(dir) })
	}
	return s.walked, 0
}

func (s *Sampler) walk(dir string) {
	n, done := int64(0), false
	defer func() {
		// Out of reach of the sampler's recover, being its own goroutine.
		if p := recover(); p != nil {
			log.Printf("measuring the disk failed: %v", p)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.walking = false
		if done {
			s.walked = n
		}
	}()
	n, done = s.size(dir), true
}

// size adds up the space the files under dir take, without following links or
// entering other volumes. The daemon runs as root and dir belongs to the job
// user, so os.Root keeps a swapped folder from leading the walk elsewhere.
func size(dir string) int64 {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return 0
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0
	}
	defer root.Close()
	var total int64
	var dev int32
	seen := map[uint64]bool{} // files with more than one name
	fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // what cannot be read is not counted
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return nil
		}
		if path == "." {
			dev = st.Dev
		}
		if st.Dev != dev {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && st.Nlink > 1 {
			if seen[st.Ino] {
				return nil
			}
			seen[st.Ino] = true
		}
		// Blocks, not length: a sparse disk image takes less than it says.
		total += st.Blocks * 512
		return nil
	})
	return total
}

func device(path string) (int32, error) {
	var st syscall.Stat_t
	err := syscall.Stat(path, &st)
	return st.Dev, err
}
