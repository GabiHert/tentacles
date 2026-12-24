//go:build selftest

package menubar

/*
#cgo CFLAGS: -DTENTACLES_SELFTEST
#include <stdlib.h>
#include "menubar.h"
*/
import "C"

import "unsafe"

// Snapshot saves PNGs of the icon and of what is on screen.
func Snapshot(prefix string) {
	p := C.CString(prefix)
	defer C.free(unsafe.Pointer(p))
	C.mbSnapshot(p)
}

// ClickIcon does what a left click does.
func ClickIcon() { C.mbClickIcon() }

// RunJS runs a script in the popover or the window, and returns its value.
func RunJS(popover bool, script string) string {
	s := C.CString(script)
	defer C.free(unsafe.Pointer(s))
	p := C.int(0)
	if popover {
		p = 1
	}
	out := C.mbRunJS(p, s)
	defer C.free(unsafe.Pointer(out))
	return C.GoString(out)
}
