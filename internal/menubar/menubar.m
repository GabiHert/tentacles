// The status item and the popover, which Wails v2 does not have. Everything
// here runs on the main thread; the exported functions hop to it.
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import "menubar.h"

extern void menubarEvent(int kind);
enum { EventPopoverShown = 1, EventPopoverHidden, EventWindowShown, EventWindowHidden, EventQuit };

@interface TentaclesPanel : NSPanel
@end
@implementation TentaclesPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (void)cancelOperation:(id)sender { mbHidePopover(); }
@end

@interface TentaclesMenuBar : NSObject <NSWindowDelegate, NSMenuDelegate>
@property(strong) NSStatusItem *item;
@property(strong) TentaclesPanel *panel;
@property(strong) WKWebView *web;
@property(weak) NSWindow *window;
@property(strong) id outside;
@property(strong) NSURL *url;
@property NSTimeInterval hiddenAt;
@property BOOL inDock;
@end

static TentaclesMenuBar *bar;

static void onMain(dispatch_block_t f) {
	if (NSThread.isMainThread) f();
	else dispatch_async(dispatch_get_main_queue(), f);
}

static WKWebView *findWebView(NSView *v) {
	if ([v isKindOfClass:WKWebView.class]) return (WKWebView *)v;
	for (NSView *s in v.subviews) {
		WKWebView *w = findWebView(s);
		if (w) return w;
	}
	return nil;
}

// The octopus, on its grid of 16, as a template image so macOS colors it for
// light, dark and highlighted menu bars. app/frontend/src/shared/Octo.tsx has
// the same drawing. While it works, its arms sway through the poses in turn.
enum { Poses = 4 };
static void drawOctopus(NSRect r, int pose) {
	NSAffineTransform *t = [NSAffineTransform transform];
	[t translateXBy:r.origin.x yBy:r.origin.y + r.size.height];
	[t scaleXBy:r.size.width / 16 yBy:-r.size.height / 16];
	[NSGraphicsContext saveGraphicsState];
	[t concat];
	[NSColor.blackColor set];
	// Each line ends at a point without a coordinate.
	const CGFloat end = -1;
	// An outer arm curls up or down; an inner one reaches out or comes in.
	BOOL leftDown = pose == 1, rightDown = pose == 3;
	CGFloat lx = rightDown ? 1 : 0, rx = leftDown ? 1 : 0;
	const CGFloat arms[] = {4.2, 8, 4.2, 9.8, 2.4, 11.6, 1, 11.6, 1, leftDown ? 13.4 : 9.8, end,
		11.8, 8, 11.8, 9.8, 13.6, 11.6, 15, 11.6, 15, rightDown ? 13.4 : 9.8, end,
		6.5, 8.5, 6.5, 12 + lx, 4.3 + lx, 14.2, 3 + lx, 14.2, end, 9.5, 8.5, 9.5, 12 + rx, 11.7 - rx, 14.2, 13 - rx, 14.2, end};
	const CGFloat head[] = {5.5, 0.5, 10.5, 0.5, 13.5, 3.5, 13.5, 7, 11.5, 9, 4.5, 9, 2.5, 7, 2.5, 3.5, end,
		3.5, 6, 3.5, 7, 5.5, 7, 5.5, 6, end, 10.5, 6, 10.5, 7, 12.5, 7, 12.5, 6, end};
	NSBezierPath *(^path)(const CGFloat *, int, BOOL) = ^(const CGFloat *p, int n, BOOL closed) {
		NSBezierPath *b = [NSBezierPath bezierPath];
		BOOL first = YES;
		for (int i = 0; i < n;) {
			if (p[i] == end) {
				if (closed) [b closePath];
				first = YES;
				i++;
				continue;
			}
			NSPoint at = NSMakePoint(p[i], p[i + 1]);
			if (first) [b moveToPoint:at];
			else [b lineToPoint:at];
			first = NO;
			i += 2;
		}
		return b;
	};
	NSBezierPath *a = path(arms, sizeof arms / sizeof *arms, NO);
	a.lineWidth = 1.3;
	[a stroke];
	NSBezierPath *h = path(head, sizeof head / sizeof *head, YES);
	h.windingRule = NSWindingRuleEvenOdd; // the eyes are holes
	[h fill];
	[NSGraphicsContext restoreGraphicsState];
}

@implementation TentaclesMenuBar

- (void)willFinishLaunching:(NSNotification *)n {
	// Wails has just asked for a Dock icon; this app lives in the menu bar.
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

- (void)didFinishLaunching:(NSNotification *)n {
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
	// Wails also takes the focus. Hiding gives it back to the app in use, and
	// unhiding lets the popover load before the first click.
	// Opening the app again, from Finder or Spotlight, shows the window.
	[NSAppleEventManager.sharedAppleEventManager setEventHandler:self andSelector:@selector(reopen:reply:)
		forEventClass:kCoreEventClass andEventID:kAEReopenApplication];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (self.inDock) return;
		[NSApp hide:nil];
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 300 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
			if (NSApp.hidden) [NSApp unhideWithoutActivation];
		});
	});
}

- (void)reopen:(NSAppleEventDescriptor *)e reply:(NSAppleEventDescriptor *)r { mbShowWindow(0, 0); }

- (void)willPowerOff:(NSNotification *)n {
	// Wails refuses the system's request to quit, which would stop a restart.
	menubarEvent(EventQuit);
}

- (void)start:(NSURL *)url size:(NSSize)size {
	for (NSWindow *w in NSApp.windows) {
		if ([w isKindOfClass:NSClassFromString(@"WailsWindow")]) self.window = w;
	}
	// The title bar is one with the page, in light and in dark. theme.css has the same colors.
	self.window.titlebarAppearsTransparent = YES;
	self.window.backgroundColor = [NSColor colorWithName:nil dynamicProvider:^NSColor *(NSAppearance *a) {
		BOOL dark = [[a bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]] isEqualToString:NSAppearanceNameDarkAqua];
		return dark ? [NSColor colorWithSRGBRed:0x14 / 255.0 green:0x17 / 255.0 blue:0x1b / 255.0 alpha:1]
			: [NSColor colorWithSRGBRed:0xfc / 255.0 green:0xfd / 255.0 blue:0xfe / 255.0 alpha:1];
	}];
	WKWebView *main = findWebView(self.window.contentView);
	NSButton *close = [self.window standardWindowButton:NSWindowCloseButton];
	close.target = self;
	close.action = @selector(closeWindow:);
	[NSNotificationCenter.defaultCenter addObserver:self selector:@selector(windowRestored:) name:NSWindowDidDeminiaturizeNotification object:self.window];

	self.url = url;
	self.item = [NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength];
	self.item.autosaveName = @"tentacles";
	self.item.button.target = self;
	self.item.button.action = @selector(clicked:);
	[self.item.button sendActionOn:NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown];

	TentaclesPanel *p = [[TentaclesPanel alloc] initWithContentRect:NSMakeRect(0, 0, size.width, size.height)
		styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
		backing:NSBackingStoreBuffered defer:NO];
	p.level = NSPopUpMenuWindowLevel;
	p.opaque = NO;
	p.backgroundColor = NSColor.clearColor;
	p.hasShadow = YES;
	p.hidesOnDeactivate = NO;
	p.releasedWhenClosed = NO;
	p.animationBehavior = NSWindowAnimationBehaviorUtilityWindow;
	p.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
	p.delegate = self;
	p.title = @"tentacles";
	// The configuration carries the wails:// handler, so the popover loads the
	// same assets and calls the same Go code as the window.
	self.web = [[WKWebView alloc] initWithFrame:p.contentView.bounds configuration:main.configuration];
	self.web.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
	[self.web setValue:@NO forKey:@"drawsBackground"];
	p.contentView.wantsLayer = YES;
	p.contentView.layer.cornerRadius = 16;
	p.contentView.layer.masksToBounds = YES;
	[p.contentView addSubview:self.web];
	[self.web loadRequest:[NSURLRequest requestWithURL:url]];
	self.panel = p;
}

- (void)clicked:(id)sender {
	NSEvent *e = NSApp.currentEvent;
	if (e.type == NSEventTypeRightMouseDown || (e.modifierFlags & NSEventModifierFlagControl)) {
		[self hidePopover];
		NSMenu *m = [NSMenu new];
		[[m addItemWithTitle:@"Open tentacles" action:@selector(openWindow:) keyEquivalent:@""] setTarget:self];
		[m addItem:NSMenuItem.separatorItem];
		[[m addItemWithTitle:@"Quit tentacles" action:@selector(quit:) keyEquivalent:@"q"] setTarget:self];
		m.delegate = self;
		self.item.menu = m;
		[self.item.button performClick:nil];
		return;
	}
	[self togglePopover];
}

// Without a menu, the next left click reaches clicked: again.
- (void)menuDidClose:(NSMenu *)menu { self.item.menu = nil; }

- (void)openWindow:(id)sender { mbShowWindow(0, 0); }
- (void)quit:(id)sender { menubarEvent(EventQuit); }
- (void)closeWindow:(id)sender { mbHideWindow(); }

- (void)windowRestored:(NSNotification *)n { menubarEvent(EventWindowShown); }

- (void)togglePopover {
	// A click on the icon can first close the popover by taking the key status
	// away. The same click must not open it again.
	if (self.panel.visible) { [self hidePopover]; return; }
	if (NSProcessInfo.processInfo.systemUptime - self.hiddenAt < 0.25) return;
	[self place];
	if (NSApp.hidden) [NSApp unhideWithoutActivation];
	// Set before the panel gets the keyboard: otherwise macOS focuses its first
	// button, and a space typed in another app at that moment presses it.
	[self.panel makeFirstResponder:self.web];
	[self.panel makeKeyAndOrderFront:nil];
	[self.item.button highlight:YES];
	__weak TentaclesMenuBar *me = self;
	self.outside = [NSEvent addGlobalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown
		handler:^(NSEvent *e) { [me hidePopover]; }];
	menubarEvent(EventPopoverShown);
}

// place centers the popover under the icon, inside the icon's screen.
- (void)place {
	NSRect b = [self.item.button.window convertRectToScreen:self.item.button.frame];
	NSScreen *screen = self.item.button.window.screen ?: NSScreen.mainScreen;
	NSRect v = screen.visibleFrame;
	NSSize s = self.panel.frame.size;
	CGFloat x = MIN(MAX(NSMidX(b) - s.width / 2, NSMinX(v) + 8), NSMaxX(v) - s.width - 8);
	[self.panel setFrameOrigin:NSMakePoint(x, NSMinY(b) - s.height - 6)];
}

- (void)hidePopover {
	if (!self.panel.visible) return;
	self.hiddenAt = NSProcessInfo.processInfo.systemUptime;
	if (self.outside) { [NSEvent removeMonitor:self.outside]; self.outside = nil; }
	[self.panel orderOut:nil];
	[self.web evaluateJavaScript:@"document.activeElement && document.activeElement.blur()" completionHandler:nil];
	[self.item.button highlight:NO];
	menubarEvent(EventPopoverHidden);
}

- (void)windowDidResignKey:(NSNotification *)n { [self hidePopover]; }

@end

void mbInstall(void) {
	bar = [TentaclesMenuBar new];
	[NSNotificationCenter.defaultCenter addObserver:bar selector:@selector(didFinishLaunching:) name:NSApplicationDidFinishLaunchingNotification object:nil];
	[NSNotificationCenter.defaultCenter addObserver:bar selector:@selector(willFinishLaunching:) name:NSApplicationWillFinishLaunchingNotification object:nil];
	[NSWorkspace.sharedWorkspace.notificationCenter addObserver:bar selector:@selector(willPowerOff:) name:NSWorkspaceWillPowerOffNotification object:nil];
}

void mbStart(const char *popoverURL, int width, int height) {
	NSURL *url = [NSURL URLWithString:@(popoverURL)];
	onMain(^{ [bar start:url size:NSMakeSize(width, height)]; });
}

// What the icon shows, for the timer that moves it.
static struct { BOOL dot, working; int pose; } icon;
static NSTimer *sway;

static NSImage *drawIcon(BOOL dot, int pose) {
	NSImage *octopus = [NSImage imageWithSize:NSMakeSize(18, 18) flipped:NO drawingHandler:^BOOL(NSRect r) { drawOctopus(r, pose); return YES; }];
	if (!dot) {
		octopus.template = YES;
		return octopus;
	}
	// A template image has one color, so the red dot needs a drawn icon.
	NSStatusBarButton *b = bar.item.button;
	NSImage *drawn = [NSImage imageWithSize:NSMakeSize(25, 18) flipped:NO drawingHandler:^BOOL(NSRect r) {
		[NSGraphicsContext saveGraphicsState];
		CGContextRef c = NSGraphicsContext.currentContext.CGContext;
		CGContextBeginTransparencyLayer(c, NULL);
		[octopus drawInRect:NSMakeRect(0, 0, 18, 18)];
		BOOL dark = [[b.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]] isEqualToString:NSAppearanceNameDarkAqua];
		[(dark ? NSColor.whiteColor : NSColor.blackColor) set];
		NSRectFillUsingOperation(NSMakeRect(0, 0, 18, 18), NSCompositingOperationSourceIn);
		CGContextEndTransparencyLayer(c);
		[NSGraphicsContext restoreGraphicsState];
		[[NSColor colorWithSRGBRed:0.90 green:0.30 blue:0.20 alpha:1] set];
		[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(19, 6, 6, 6)] fill];
		return YES;
	}];
	drawn.cacheMode = NSImageCacheNever; // its color follows the menu bar
	return drawn;
}

// Each is drawn once: the arms may move for hours.
static NSImage *iconImage(BOOL dot, int pose) {
	static NSImage *drawn[2][Poses];
	if (!drawn[dot][pose]) drawn[dot][pose] = drawIcon(dot, pose);
	return drawn[dot][pose];
}

// moveIcon takes the next pose, or goes back to rest. It keeps still when the
// person asked for less motion, or when the Mac saves power.
static void moveIcon(void) {
	BOOL still = !icon.working || NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion || NSProcessInfo.processInfo.lowPowerModeEnabled;
	int next = still ? 0 : (icon.pose + 1) % Poses;
	if (next == icon.pose) return;
	icon.pose = next;
	bar.item.button.image = iconImage(icon.dot, icon.pose);
}

void mbSetIcon(int dimmed, int dot, int count, const char *label) {
	NSString *say = @(label);
	onMain(^{
		icon.dot = dot != 0;
		icon.working = count > 0;
		if (!icon.working) {
			[sway invalidate];
			sway = nil;
			icon.pose = 0;
		} else if (!sway) {
			sway = [NSTimer timerWithTimeInterval:0.5 repeats:YES block:^(NSTimer *t) { moveIcon(); }];
			sway.tolerance = 0.1;
			[NSRunLoop.mainRunLoop addTimer:sway forMode:NSRunLoopCommonModes];
		}
		NSStatusBarButton *b = bar.item.button;
		b.image = iconImage(icon.dot, icon.pose);
		b.imagePosition = count > 0 ? NSImageLeft : NSImageOnly;
		b.title = count > 0 ? [NSString stringWithFormat:@" %d", count] : @"";
		b.appearsDisabled = dimmed != 0;
		b.accessibilityLabel = say;
		b.toolTip = say;
	});
}

void mbShowWindow(int width, int height) {
	onMain(^{
		[bar hidePopover];
		BOOL was = bar.window.visible;
		// A Dock icon and a menu bar only while there is a window.
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		bar.inDock = YES;
		if (width > 0 && !was) {
			[bar.window setContentSize:NSMakeSize(width, height)];
			[bar.window center];
		}
		if (NSApp.hidden) [NSApp unhideWithoutActivation];
		if (bar.window.miniaturized) [bar.window deminiaturize:nil];
		// Otherwise macOS focuses the first control, with a ring nobody asked for.
		if (!was) [bar.window makeFirstResponder:findWebView(bar.window.contentView)];
		[bar.window makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
		menubarEvent(EventWindowShown);
	});
}

void mbHideWindow(void) {
	onMain(^{
		[bar.window orderOut:nil];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		bar.inDock = NO;
		menubarEvent(EventWindowHidden);
	});
}

void mbTogglePopover(void) { onMain(^{ [bar togglePopover]; }); }
void mbHidePopover(void) { onMain(^{ [bar hidePopover]; }); }

void mbSetPopoverHeight(int height) {
	onMain(^{
		NSRect f = bar.panel.frame;
		f.origin.y += f.size.height - height;
		f.size.height = height;
		[bar.panel setFrame:f display:YES];
	});
}

#ifdef TENTACLES_SELFTEST // set by selftest.go, never in a normal build

// mbSnapshot saves what the icon, the popover and the window show, without
// the screen recording permission.
static void savePNG(NSBitmapImageRep *r, NSString *path) {
	[[r representationUsingType:NSBitmapImageFileTypePNG properties:@{}] writeToFile:path atomically:YES];
}
void mbSnapshot(const char *prefix) {
	NSString *p = @(prefix);
	onMain(^{
		NSView *b = bar.item.button;
		NSBitmapImageRep *r = [b bitmapImageRepForCachingDisplayInRect:b.bounds];
		[b cacheDisplayInRect:b.bounds toBitmapImageRep:r];
		savePNG(r, [p stringByAppendingString:@"-icon.png"]);
		for (NSArray *a in @[@[bar.web, @"-popover.png"], @[findWebView(bar.window.contentView), @"-window.png"]]) {
			if (![[a[0] window] isVisible]) continue;
			[(WKWebView *)a[0] takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *i, NSError *e) {
				if (i) savePNG([NSBitmapImageRep imageRepWithData:i.TIFFRepresentation], [p stringByAppendingString:a[1]]);
			}];
		}
	});
}

void mbClickIcon(void) { onMain(^{ [bar.item.button performClick:nil]; }); }

// mbRunJS returns what the script evaluates to, as text. Not for the main
// thread, which it waits for.
char *mbRunJS(int popover, const char *script) {
	NSString *js = @(script);
	__block char *out = NULL;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		WKWebView *w = popover ? bar.web : findWebView(bar.window.contentView);
		[w evaluateJavaScript:js completionHandler:^(id v, NSError *e) {
			out = strdup([NSString stringWithFormat:@"%@", e ? e.userInfo[@"WKJavaScriptExceptionMessage"] : v].UTF8String);
			dispatch_semaphore_signal(done);
		}];
	});
	dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC));
	return out ?: strdup("no answer");
}

#endif
