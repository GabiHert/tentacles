package claudeapps

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

static NSArray<NSRunningApplication *> *claudeRunning(void) {
	return [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.anthropic.claudefordesktop"];
}

// Returns 0 when Claude is not running. *since is 0 when macOS does not say.
static int claudeSince(double *since) {
	@autoreleasepool {
		for (NSRunningApplication *app in claudeRunning()) {
			if (app.terminated) continue;
			*since = app.launchDate.timeIntervalSince1970;
			return 1;
		}
		return 0;
	}
}

static void claudeQuit(void) {
	@autoreleasepool {
		for (NSRunningApplication *app in claudeRunning()) [app terminate];
	}
}

static int claudeOpen(const char *path) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
		return [[NSWorkspace sharedWorkspace] openURL:url] ? 1 : 0;
	}
}
*/
import "C"

import (
	"errors"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

var errIsolated = errors.New("TENTACLES_HOME is set, so the real Claude Desktop is left alone")

// realApp finds Claude.app in /Applications or in home's Applications. With
// TENTACLES_HOME set it never looks at, quits or opens the running app.
func realApp(home string) App {
	a := App{
		Installed: func() string {
			for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
				path := filepath.Join(dir, "Claude.app")
				if _, err := os.Stat(path); err == nil {
					return path
				}
			}
			return ""
		},
		Running: func() (time.Time, bool) {
			var since C.double
			if C.claudeSince(&since) == 0 {
				return time.Time{}, false
			}
			if since == 0 {
				return time.Now(), true // unknown: do not ask for a restart
			}
			return time.UnixMicro(int64(float64(since) * 1e6)), true
		},
		Quit: func() error { C.claudeQuit(); return nil },
		Open: func(path string) error {
			p := C.CString(path)
			defer C.free(unsafe.Pointer(p))
			if C.claudeOpen(p) == 0 {
				return errors.New("macOS did not open Claude Desktop")
			}
			return nil
		},
	}
	if os.Getenv("TENTACLES_HOME") != "" {
		a.Running = func() (time.Time, bool) { return time.Time{}, false }
		a.Quit = func() error { return errIsolated }
		a.Open = func(string) error { return errIsolated }
	}
	return a
}
