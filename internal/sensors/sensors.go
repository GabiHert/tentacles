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

// Whether a Mac is at the other end of a USB-C port: an Apple device that can
// both give and take power. Chargers only give. macOS does not document this
// list, so without it the answer is no, and power counts as a charger's.
static int mac_connected(void) {
	io_service_t s = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("AppleSmartBattery"));
	if (!s) return 0;
	CFTypeRef all = IORegistryEntryCreateCFProperty(s, CFSTR("FedDetails"), kCFAllocatorDefault, 0);
	IOObjectRelease(s);
	if (!all) return 0;
	int found = 0;
	if (CFGetTypeID(all) == CFArrayGetTypeID()) {
		for (CFIndex i = 0; i < CFArrayGetCount(all); i++) {
			CFDictionaryRef p = CFArrayGetValueAtIndex(all, i);
			if (CFGetTypeID(p) == CFDictionaryGetTypeID() && number(p, CFSTR("FedVendorID")) == 0x05ac &&
				number(p, CFSTR("FedDualRolePower"))) found = 1;
		}
	}
	CFRelease(all);
	return found;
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

import "errors"

// macWatts is the most a Mac gives through a port. Displays and chargers of
// Apple give more.
const macWatts = 15

// MacConnected says whether another Mac seems to be at the end of a USB-C
// cable.
func MacConnected() bool { return C.mac_connected() == 1 }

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
		FromMac: ac == 1 && MacConnected() && C.adapter_watts() <= macWatts}, nil
}
