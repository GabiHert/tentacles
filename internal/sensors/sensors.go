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
*/
import "C"

import "errors"

type Reading struct {
	LidClosed     bool
	OnAC          bool
	SleepDisabled bool
}

func Read() (Reading, error) {
	lid, ac := C.lid_closed(), C.on_ac()
	if lid < 0 {
		return Reading{}, errors.New("o macOS não informou o estado da tampa")
	}
	if ac < 0 {
		return Reading{}, errors.New("o macOS não informou a fonte de energia")
	}
	// macOS omits SleepDisabled until it is first set.
	return Reading{lid == 1, ac == 1, C.sleep_disabled() == 1}, nil
}
