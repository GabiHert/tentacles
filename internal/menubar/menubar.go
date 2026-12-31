// Package menubar puts the octopus in the macOS menu bar, with a popover that
// shares the assets and the Go code of the Wails window. Wails v2 has neither.
package menubar

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
#include "menubar.h"
*/
import "C"

import (
	"sync"
	"sync/atomic"
	"unsafe"
)

// Event is something the person did to the menu bar item or the windows.
type Event int

const (
	PopoverShown Event = iota + 1
	PopoverHidden
	WindowShown
	WindowHidden
	Quit
)

var (
	mu      sync.Mutex
	handler func(Event)

	windowVisible, popoverVisible atomic.Bool
)

// These never ask the main thread, which may be waiting for the caller when
// the app quits. A window in the Dock counts as visible.
func WindowVisible() bool  { return windowVisible.Load() }
func PopoverVisible() bool { return popoverVisible.Load() }

//export menubarEvent
func menubarEvent(kind C.int) {
	switch Event(kind) {
	case PopoverShown, PopoverHidden:
		popoverVisible.Store(Event(kind) == PopoverShown)
	case WindowShown, WindowHidden:
		windowVisible.Store(Event(kind) == WindowShown)
	}
	mu.Lock()
	h := handler
	mu.Unlock()
	if h != nil {
		go h(Event(kind)) // never block the main thread
	}
}

// Install must run before wails.Run: it keeps the app out of the Dock from
// its first moment.
func Install(onEvent func(Event)) {
	mu.Lock()
	handler = onEvent
	mu.Unlock()
	C.mbInstall()
}

// Start adds the icon and loads the popover. Call it from OnStartup.
func Start(popoverURL string, width, height int) {
	u := C.CString(popoverURL)
	defer C.free(unsafe.Pointer(u))
	C.mbStart(u, C.int(width), C.int(height))
}

// Icon is what the octopus says.
type Icon struct {
	Jobs     int    // running now, shown as a number; the arms move meanwhile
	NeedsYou bool   // a red dot
	Dimmed   bool   // no Mac takes jobs
	Label    string // for VoiceOver and the tooltip
}

func SetIcon(i Icon) {
	l := C.CString(i.Label)
	defer C.free(unsafe.Pointer(l))
	C.mbSetIcon(flag(i.Dimmed), flag(i.NeedsYou), C.int(i.Jobs), l)
}

func flag(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// ShowWindow brings the window up. A size applies only if it was hidden; zero
// keeps the last one.
func ShowWindow(width, height int) { C.mbShowWindow(C.int(width), C.int(height)) }
func HideWindow()                  { C.mbHideWindow() }
func TogglePopover()               { C.mbTogglePopover() }
func HidePopover()                 { C.mbHidePopover() }
func SetPopoverHeight(h int)       { C.mbSetPopoverHeight(C.int(h)) }
