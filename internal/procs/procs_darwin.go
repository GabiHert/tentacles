package procs

import (
	"bytes"
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

const zombie = 5 // SZOMB

// List returns the live processes of one user.
func List(uid int) ([]Proc, error) {
	ks, err := unix.SysctlKinfoProcSlice("kern.proc.uid", uid)
	if err != nil {
		return nil, err
	}
	out := make([]Proc, 0, len(ks))
	for _, k := range ks {
		if k.Proc.P_stat == zombie {
			continue
		}
		pid := int(k.Proc.P_pid)
		start := k.Proc.P_starttime
		out = append(out, Proc{
			PID: pid, PPID: int(k.Eproc.Ppid),
			Start: time.Unix(start.Sec, int64(start.Usec)*1000),
			Path:  execPath(pid),
		})
	}
	return out, nil
}

// execPath is empty when macOS does not say, which makes the process a victim.
func execPath(pid int) string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 5 {
		return ""
	}
	b = b[4:] // argc
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// KillAll kills until nothing is left, since a job can start others meanwhile.
func KillAll(uid int, self string) (int, error) {
	seen := map[int]bool{}
	for range 10 {
		all, err := List(uid)
		if err != nil {
			return len(seen), err
		}
		victims := Victims(all, self, time.Now())
		if len(victims) == 0 {
			return len(seen), nil
		}
		for _, p := range victims {
			// The process may already be gone; the next pass tells.
			_ = unix.Kill(p.PID, unix.SIGKILL)
			seen[p.PID] = true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return len(seen), errors.New("ainda há processos vivos depois de 10 tentativas")
}
