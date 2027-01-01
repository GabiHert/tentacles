// Package sensors reads the lid, the charger and the sleep switch from macOS.
package sensors

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <IOKit/IOKitLib.h>
#include <IOKit/ps/IOPowerSources.h>
#include <IOKit/ps/IOPSKeys.h>

// Returns 1 or 0, or -1 when the property is missing.
static int root_bool(CFStringRef key) {
	io_service_t s = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("IOPMrootDomain"));
	if (!s) return -1;
	CFTypeRef v = IORegistryEntryCreateCFProperty(s, key, kCFAllocatorDefault, 0);
	IOObjectRelease(s);
	if (!v) return -1;
	int r = CFGetTypeID(v) == CFBooleanGetTypeID() ? CFBooleanGetValue(v) : -1;
	CFRelease(v);
	return r;
}
static int lid_closed(void) { return root_bool(CFSTR("AppleClamshellState")); }
static int sleep_disabled(void) { return root_bool(CFSTR("SleepDisabled")); }
static int on_ac(void) {
	CFTypeRef info = IOPSCopyPowerSourcesInfo();
	if (!info) return -1;
	CFStringRef t = IOPSGetProvidingPowerSourceType(info);
	int r = t ? CFStringCompare(t, CFSTR(kIOPMACPowerKey), 0) == kCFCompareEqualTo : -1;
	CFRelease(info);
	return r;
}

static int number(CFDictionaryRef d, CFStringRef key) {
	int v = 0;
	CFTypeRef n = CFDictionaryGetValue(d, key);
	if (n && CFGetTypeID(n) == CFNumberGetTypeID()) CFNumberGetValue(n, kCFNumberIntType, &v);
	return v;
}

enum { max_ports = 8 };
struct port { int vendor, dual, gives; };

// Lists what is at the other end of each port. macOS does not document this
// list; without it there are none.
static int ports(struct port *out) {
	io_service_t s = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("AppleSmartBattery"));
	if (!s) return 0;
	CFTypeRef all = IORegistryEntryCreateCFProperty(s, CFSTR("FedDetails"), kCFAllocatorDefault, 0);
	IOObjectRelease(s);
	if (!all) return 0;
	int n = 0;
	if (CFGetTypeID(all) == CFArrayGetTypeID()) {
		for (CFIndex i = 0; i < CFArrayGetCount(all) && n < max_ports; i++) {
			CFDictionaryRef p = CFArrayGetValueAtIndex(all, i);
			if (CFGetTypeID(p) != CFDictionaryGetTypeID()) continue;
			out[n++] = (struct port){number(p, CFSTR("FedVendorID")), number(p, CFSTR("FedDualRolePower")),
				number(p, CFSTR("FedPortPowerRole"))};
		}
	}
	CFRelease(all);
	return n;
}

// The power in use, in watts, or 0 when it is not said. macOS uses the
// strongest source, so with a charger connected too this is the charger's.
static int adapter_watts(void) {
	CFDictionaryRef d = IOPSCopyExternalPowerAdapterDetails();
	if (!d) return 0;
	int w = number(d, CFSTR(kIOPSPowerAdapterWattsKey));
	CFRelease(d);
	return w;
}
*/
import "C"

import (
	"errors"
	"slices"
)

// macWatts is the most a Mac gives through a port. Displays and chargers of
// Apple give more.
const macWatts = 15

const apple = 0x05ac

// port is a USB-C port and what is at its other end.
type port struct {
	vendor int  // 0 when nothing is there, or the owner did not allow it yet
	dual   bool // it can both give and take power; chargers only give
	gives  bool // this Mac gives the power
}

func (p port) mac() bool { return p.vendor == apple && p.dual }

// maybeMac also counts what was not allowed yet, when it takes power from this
// Mac.
func (p port) maybeMac() bool { return p.mac() || p.vendor == 0 && p.dual && p.gives }

func usbPorts() []port {
	var list [C.max_ports]C.struct_port
	out := make([]port, C.ports(&list[0]))
	for i := range out {
		out[i] = port{int(list[i].vendor), list[i].dual != 0, list[i].gives != 0}
	}
	return out
}

// fromMac says whether the power in use comes from another Mac. When macOS
// does not say what is connected the answer is no, and it counts as a charger's.
func fromMac(ports []port, watts int) bool {
	return slices.ContainsFunc(ports, port.mac) && watts <= macWatts
}

// MaybeMac says whether another Mac seems to be at the end of a USB-C cable,
// allowed or not. It is only for hints: the guard does not use it.
func MaybeMac() bool { return slices.ContainsFunc(usbPorts(), port.maybeMac) }

type Reading struct {
	LidClosed     bool
	OnAC          bool
	FromMac       bool // that power comes from another Mac
	SleepDisabled bool
}

func Read() (Reading, error) {
	lid, ac := C.lid_closed(), C.on_ac()
	if lid < 0 {
		return Reading{}, errors.New("macOS did not report the lid state")
	}
	if ac < 0 {
		return Reading{}, errors.New("macOS did not report the power source")
	}
	// macOS omits SleepDisabled until it is first set.
	return Reading{LidClosed: lid == 1, OnAC: ac == 1, SleepDisabled: C.sleep_disabled() == 1,
		FromMac: ac == 1 && fromMac(usbPorts(), int(C.adapter_watts()))}, nil
}
