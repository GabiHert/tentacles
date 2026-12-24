package stats

/*
#include <mach/mach.h>
#include <stdint.h>
#include <string.h>
#include <sys/attr.h>
#include <sys/mount.h>
#include <unistd.h>

// mach_host_self gives a new port right every time, so each use releases it.
static int cpu_ticks(uint32_t out[4]) {
	host_cpu_load_info_data_t info;
	mach_msg_type_number_t n = HOST_CPU_LOAD_INFO_COUNT;
	mach_port_t host = mach_host_self();
	kern_return_t r = host_statistics(host, HOST_CPU_LOAD_INFO, (host_info_t)&info, &n);
	mach_port_deallocate(mach_task_self(), host);
	if (r != KERN_SUCCESS) return -1;
	out[0] = info.cpu_ticks[CPU_STATE_USER];
	out[1] = info.cpu_ticks[CPU_STATE_SYSTEM];
	out[2] = info.cpu_ticks[CPU_STATE_IDLE];
	out[3] = info.cpu_ticks[CPU_STATE_NICE];
	return 0;
}

// Used memory is what is active, wired or compressed.
static int64_t used_memory(void) {
	vm_statistics64_data_t vm;
	mach_msg_type_number_t n = HOST_VM_INFO64_COUNT;
	vm_size_t page = 0;
	mach_port_t host = mach_host_self();
	kern_return_t r = host_statistics64(host, HOST_VM_INFO64, (host_info64_t)&vm, &n);
	if (r == KERN_SUCCESS) r = host_page_size(host, &page);
	mach_port_deallocate(mach_task_self(), host);
	if (r != KERN_SUCCESS) return -1;
	return ((int64_t)vm.active_count + vm.wire_count + vm.compressor_page_count) * (int64_t)page;
}

// The space a volume uses and its quota, 0 when it has none. statfs cannot
// tell: on APFS the free space is shared by every volume.
static int volume_space(const char *mount, int64_t *used, int64_t *quota) {
	struct attrlist want;
	memset(&want, 0, sizeof want);
	want.bitmapcount = ATTR_BIT_MAP_COUNT;
	want.commonattr = ATTR_CMN_RETURNED_ATTRS;
	want.volattr = ATTR_VOL_INFO | ATTR_VOL_SPACEUSED | ATTR_VOL_QUOTA_SIZE;
	struct {
		uint32_t length;
		attribute_set_t returned;
		off_t used;
		off_t quota;
	} __attribute__((aligned(4), packed)) got;
	memset(&got, 0, sizeof got);
	if (getattrlist(mount, &want, &got, sizeof got, FSOPT_PACK_INVAL_ATTRS)) return -1;
	*used = (got.returned.volattr & ATTR_VOL_SPACEUSED) ? got.used : -1;
	*quota = (got.returned.volattr & ATTR_VOL_QUOTA_SIZE) ? got.quota : 0;
	return 0;
}
*/
import "C"

import (
	"errors"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func cpuTicks() (Ticks, error) {
	var t [4]C.uint32_t
	if C.cpu_ticks(&t[0]) != 0 {
		return Ticks{}, errors.New("macOS did not report the processor load")
	}
	return Ticks{uint32(t[0]), uint32(t[1]), uint32(t[2]), uint32(t[3])}, nil
}

func memory() (used, total int64, err error) {
	n, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0, 0, err
	}
	if used = int64(C.used_memory()); used < 0 || n == 0 {
		return 0, 0, errors.New("macOS did not report the memory in use")
	}
	return used, int64(n), nil
}

func uptime() (time.Duration, error) {
	t, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return 0, err
	}
	return time.Since(time.Unix(t.Sec, int64(t.Usec)*1000)), nil
}

// volume is what the volume holding path uses, and its limit: the quota, or
// the size of the disk when it has none.
func volume(path string) (used, limit int64, err error) {
	var v syscall.Statfs_t
	if err := syscall.Statfs(path, &v); err != nil {
		return 0, 0, err
	}
	var u, q C.int64_t
	if C.volume_space((*C.char)(unsafe.Pointer(&v.Mntonname[0])), &u, &q) != 0 {
		u, q = -1, 0
	}
	used, limit = int64(u), int64(q)
	if used < 0 {
		used = int64(v.Blocks-v.Bfree) * int64(v.Bsize)
	}
	if limit <= 0 {
		limit = int64(v.Blocks) * int64(v.Bsize)
	}
	return used, limit, nil
}
