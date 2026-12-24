// Package native is what the app asks of macOS besides its windows:
// notifications, opening at login, the clipboard and Finder.
package native

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework ServiceManagement -framework UserNotifications
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"errors"
	"strings"
	"sync"
	"unsafe"
)

// NotificationSettings is the System Settings page for this app.
func NotificationSettings() string {
	id := C.nativeBundleID()
	defer C.free(unsafe.Pointer(id))
	return "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=" + C.GoString(id)
}

var (
	mu     sync.Mutex
	opened func(payload string)
)

//export nativeNotificationOpened
func nativeNotificationOpened(p *C.char) {
	s := C.GoString(p)
	mu.Lock()
	f := opened
	mu.Unlock()
	if f != nil {
		go f(s) // never block the main thread
	}
}

// StartNotifications registers the buttons a notification may have. onOpen
// gets the payload of the notification a person clicked.
func StartNotifications(buttons []string, onOpen func(payload string)) {
	mu.Lock()
	opened = onOpen
	mu.Unlock()
	with(func(c []*C.char) { C.nativeStartNotifications(c[0]) }, strings.Join(buttons, "\n"))
}

// AskNotifications shows macOS's question the first time, and nothing later.
func AskNotifications() { C.nativeAskNotifications() }

// Notify replaces an earlier notification with the same id.
func Notify(id, title, body, button, payload string) {
	with(func(c []*C.char) { C.nativeNotify(c[0], c[1], c[2], c[3], c[4]) }, id, title, body, button, payload)
}

// NotificationsBlocked is true once the person refused them.
func NotificationsBlocked() bool { return C.nativeNotificationsBlocked() != 0 }

func LoginItem() bool { return C.nativeLoginItem() != 0 }

func SetLoginItem(on bool) error {
	v := C.int(0)
	if on {
		v = 1
	}
	e := C.nativeSetLoginItem(v)
	if e == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(e))
	return errors.New(C.GoString(e))
}

func Copy(text string)   { with(func(c []*C.char) { C.nativeCopy(c[0]) }, text) }
func OpenURL(url string) { with(func(c []*C.char) { C.nativeOpenURL(c[0]) }, url) }

// Reveal selects a file in Finder.
func Reveal(path string) { with(func(c []*C.char) { C.nativeReveal(c[0]) }, path) }

func with(f func([]*C.char), args ...string) {
	c := make([]*C.char, len(args))
	for i, a := range args {
		c[i] = C.CString(a)
		defer C.free(unsafe.Pointer(c[i]))
	}
	f(c)
}
