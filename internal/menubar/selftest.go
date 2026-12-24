//go:build selftest

package menubar

/*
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
