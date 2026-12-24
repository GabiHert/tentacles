package jobs

/*
#include <libproc.h>
#include <stdint.h>
#include <string.h>
#include <sys/resource.h>
#include <unistd.h>

// The footprint is what Activity Monitor shows as a process's memory.
static int64_t footprint(int pid) {
	struct rusage_info_v2 ri;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V2, (rusage_info_t *)&ri)) return 0;
	return (int64_t)ri.ri_phys_footprint;
}

static int working_folder(int pid, char *out, int size) {
	struct proc_vnodepathinfo v;
	if (proc_pidinfo(pid, PROC_PIDVNODEPATHINFO, 0, &v, sizeof v) != sizeof v) return -1;
	strlcpy(out, v.pvi_cdir.vip_path, size);
	return 0;
}
*/
import "C"

import (
	"bytes"
	"encoding/binary"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	procStopped = 4 // SSTOP
	procZombie  = 5 // SZOMB
)

// Memory is the Mac's, in bytes.
func (ThisMac) Memory() int64 {
	n, _ := unix.SysctlUint64("hw.memsize")
	return int64(n)
}

func (ThisMac) CPUs() int { return runtime.NumCPU() }

// Pressed is macOS saying that memory is critically short.
func (ThisMac) Pressed() bool {
	level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level")
	return err == nil && level >= 4
}

func (ThisMac) DiskFree(dir string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

// Processes are the live processes of this user.
func (ThisMac) Processes() ([]Process, error) {
	ks, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}
	out := make([]Process, 0, len(ks))
	var folder [4096]C.char
	for _, k := range ks {
		if k.Proc.P_stat == procZombie {
			continue
		}
		pid := int(k.Proc.P_pid)
		p := Process{
			PID: pid, PPID: int(k.Eproc.Ppid), PGID: int(k.Eproc.Pgid), Start: started(k),
			Footprint: int64(C.footprint(C.int(pid))), Stopped: k.Proc.P_stat == procStopped,
		}
		p.SID, _ = unix.Getsid(pid)
		p.Path, p.Job = arguments(pid)
		if C.working_folder(C.int(pid), &folder[0], C.int(len(folder))) == 0 {
			p.Cwd = C.GoString(&folder[0])
		}
		out = append(out, p)
	}
	return out, nil
}

func started(k unix.KinfoProc) int64 {
	return k.Proc.P_starttime.Sec*1e6 + int64(k.Proc.P_starttime.Usec)
}

// startOf is when a process began, or 0.
func startOf(pid int) int64 {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0
	}
	return started(*k)
}

// arguments are a process's program and the job its environment names. macOS
// does not show the environment of its own programs.
func arguments(pid int) (path, job string) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 5 {
		return "", ""
	}
	argc := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return "", ""
	}
	path = string(b[:i])
	words := bytes.Split(bytes.TrimLeft(b[i:], "\x00"), []byte{0})
	for _, w := range words[min(argc, len(words)):] {
		if v, ok := bytes.CutPrefix(w, []byte(jobVariable+"=")); ok {
			return path, string(v)
		}
	}
	return path, ""
}

// clone copies a folder without taking space until one side changes.
func clone(from, to string) error { return unix.Clonefile(from, to, unix.CLONE_NOFOLLOW) }
