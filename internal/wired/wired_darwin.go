package wired

/*
#cgo LDFLAGS: -framework SystemConfiguration -framework IOKit -framework CoreFoundation
#include <IOKit/IOKitLib.h>
#include <SystemConfiguration/SystemConfiguration.h>
#include <dns_sd.h>
#include <net/if.h>
#include <net/if_media.h>
#include <netinet/in.h>
#include <poll.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/sockio.h>
#include <time.h>
#include <unistd.h>

// Writes the names of the interfaces of a type, one per line. Those of virtual
// machines and VPNs are not network hardware, and macOS leaves them out.
static void names_of(const char *want, char *out, size_t size) {
	out[0] = 0;
	CFArrayRef all = SCNetworkInterfaceCopyAll();
	if (!all) return;
	for (CFIndex i = 0; i < CFArrayGetCount(all); i++) {
		SCNetworkInterfaceRef n = CFArrayGetValueAtIndex(all, i);
		CFStringRef type = SCNetworkInterfaceGetInterfaceType(n), bsd = SCNetworkInterfaceGetBSDName(n);
		char t[32], b[IFNAMSIZ];
		if (!type || !bsd || !CFStringGetCString(type, t, sizeof t, kCFStringEncodingUTF8) ||
			!CFStringGetCString(bsd, b, sizeof b, kCFStringEncodingUTF8)) continue;
		if (want[0] ? strcmp(t, want) : strcmp(t, "Ethernet") && strcmp(t, "Bridge")) continue;
		strlcat(out, b, size);
		strlcat(out, "\n", size);
	}
	CFRelease(all);
}

// Writes the names of the interfaces that a USB cable between two computers
// makes (NCM), one per line, on the side of the USB host and of the device.
static void usb_names(char *out, size_t size) {
	out[0] = 0;
	io_iterator_t all;
	if (IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("IOEthernetInterface"), &all)) return;
	for (io_service_t n; (n = IOIteratorNext(all)); IOObjectRelease(n)) {
		io_service_t driver;
		if (IORegistryEntryGetParentEntry(n, kIOServicePlane, &driver)) continue;
		io_name_t class = "";
		IOObjectGetClass(driver, class);
		IOObjectRelease(driver);
		if (!strstr(class, "USB") || !strstr(class, "NCM")) continue;
		CFTypeRef bsd = IORegistryEntryCreateCFProperty(n, CFSTR("BSD Name"), kCFAllocatorDefault, 0);
		if (!bsd) continue;
		char b[IFNAMSIZ];
		// The others, such as anpi0, are for macOS itself.
		if (CFGetTypeID(bsd) == CFStringGetTypeID() && CFStringGetCString(bsd, b, sizeof b, kCFStringEncodingUTF8) &&
			!strncmp(b, "en", 2)) {
			strlcat(out, b, size);
			strlcat(out, "\n", size);
		}
		CFRelease(bsd);
	}
	IOObjectRelease(all);
}

// Whether something is at the other end of the cable.
static int link_active(const char *name) {
	int s = socket(AF_INET, SOCK_DGRAM, 0);
	if (s < 0) return 0;
	struct ifmediareq m;
	memset(&m, 0, sizeof m);
	strlcpy(m.ifm_name, name, sizeof m.ifm_name);
	int ok = ioctl(s, SIOCGIFMEDIA, &m) == 0 && (m.ifm_status & IFM_AVALID) && (m.ifm_status & IFM_ACTIVE);
	close(s);
	return ok;
}

enum { max_found = 8 };
struct found { int n, done; struct in6_addr a[max_found]; };

static void on_address(DNSServiceRef ref, DNSServiceFlags flags, uint32_t index, DNSServiceErrorType err,
	const char *host, const struct sockaddr *sa, uint32_t ttl, void *ctx) {
	struct found *f = ctx;
	if (err == kDNSServiceErr_NoError && (flags & kDNSServiceFlagsAdd) && sa && sa->sa_family == AF_INET6) {
		struct in6_addr a = ((const struct sockaddr_in6 *)sa)->sin6_addr;
		if (IN6_IS_ADDR_LINKLOCAL(&a) && f->n < max_found) {
			a.s6_addr[2] = a.s6_addr[3] = 0; // the kernel may keep the interface here
			f->a[f->n++] = a;
		}
	}
	f->done = !(flags & kDNSServiceFlagsMoreComing);
}

// Asks for the link-local addresses of a name on one interface only.
static void look_up(uint32_t index, const char *name, int ms, struct found *f) {
	DNSServiceRef ref;
	if (DNSServiceGetAddrInfo(&ref, 0, index, kDNSServiceProtocol_IPv6, name, on_address, f)) return;
	struct pollfd p = {DNSServiceRefSockFD(ref), POLLIN, 0};
	uint64_t end = clock_gettime_nsec_np(CLOCK_MONOTONIC) + (uint64_t)ms * 1000000;
	while (!(f->n && f->done)) {
		uint64_t now = clock_gettime_nsec_np(CLOCK_MONOTONIC);
		if (now >= end || poll(&p, 1, (int)((end - now) / 1000000) + 1) <= 0) break;
		if (DNSServiceProcessResult(ref)) break;
	}
	DNSServiceRefDeallocate(ref);
}
*/
import "C"

import (
	"net/netip"
	"strings"
	"time"
	"unsafe"
)

// physical names this Mac's interfaces of a type, or the wired ones.
func physical(kind string) []string {
	want := C.CString(kind)
	defer C.free(unsafe.Pointer(want))
	var out [2048]C.char
	C.names_of(want, &out[0], C.size_t(len(out)))
	return strings.Fields(C.GoString(&out[0]))
}

// usb names the interfaces that a USB cable to another computer makes.
func usb() []string {
	var out [2048]C.char
	C.usb_names(&out[0], C.size_t(len(out)))
	return strings.Fields(C.GoString(&out[0]))
}

// Up says whether an interface has a link: a cable with something awake at
// its other end.
func Up(name string) bool {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	return C.link_active(n) == 1
}

func resolve(index int, name string, wait time.Duration) (found []netip.Addr) {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	f := (*C.struct_found)(C.calloc(1, C.sizeof_struct_found))
	defer C.free(unsafe.Pointer(f))
	C.look_up(C.uint32_t(index), n, C.int(wait.Milliseconds()), f)
	for i := range int(f.n) {
		found = append(found, netip.AddrFrom16(*(*[16]byte)(unsafe.Pointer(&f.a[i]))))
	}
	return found
}
