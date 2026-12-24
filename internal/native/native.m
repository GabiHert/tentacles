// What the app asks of macOS besides its windows.
#import <Cocoa/Cocoa.h>
#import <ServiceManagement/ServiceManagement.h>
#import <UserNotifications/UserNotifications.h>
#import "native.h"

extern void nativeNotificationOpened(char *payload);

static BOOL hasBundle(void) { return NSBundle.mainBundle.bundleIdentifier != nil; }

@interface TentaclesNotifications : NSObject <UNUserNotificationCenterDelegate>
@end
@implementation TentaclesNotifications
- (void)userNotificationCenter:(UNUserNotificationCenter *)c willPresentNotification:(UNNotification *)n
		withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
	done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}
- (void)userNotificationCenter:(UNUserNotificationCenter *)c didReceiveNotificationResponse:(UNNotificationResponse *)r
		withCompletionHandler:(void (^)(void))done {
	if (![r.actionIdentifier isEqualToString:UNNotificationDismissActionIdentifier]) {
		NSString *p = r.notification.request.content.userInfo[@"payload"];
		if (p) nativeNotificationOpened((char *)p.UTF8String);
	}
	done();
}
@end

static TentaclesNotifications *delegate;

// Each button is a category, and macOS wants all of them registered up front.
void nativeStartNotifications(const char *buttons) {
	if (!hasBundle()) return;
	delegate = [TentaclesNotifications new];
	UNUserNotificationCenter *c = UNUserNotificationCenter.currentNotificationCenter;
	c.delegate = delegate;
	NSMutableSet *all = [NSMutableSet set];
	for (NSString *b in [@(buttons) componentsSeparatedByString:@"\n"]) {
		UNNotificationAction *a = [UNNotificationAction actionWithIdentifier:b title:b options:UNNotificationActionOptionForeground];
		[all addObject:[UNNotificationCategory categoryWithIdentifier:b actions:@[a] intentIdentifiers:@[] options:0]];
	}
	[c setNotificationCategories:all];
}

void nativeAskNotifications(void) {
	if (!hasBundle()) return;
	[UNUserNotificationCenter.currentNotificationCenter
		requestAuthorizationWithOptions:UNAuthorizationOptionAlert | UNAuthorizationOptionSound
		completionHandler:^(BOOL ok, NSError *e) {}];
}

void nativeNotify(const char *ident, const char *title, const char *body, const char *button, const char *payload) {
	if (!hasBundle()) return;
	UNMutableNotificationContent *m = [UNMutableNotificationContent new];
	m.title = @(title);
	m.body = @(body);
	m.categoryIdentifier = @(button);
	m.userInfo = @{@"payload": @(payload)};
	[UNUserNotificationCenter.currentNotificationCenter
		addNotificationRequest:[UNNotificationRequest requestWithIdentifier:@(ident) content:m trigger:nil]
		withCompletionHandler:^(NSError *e) {
			if (e) NSLog(@"tentacles: notification: %@", e.localizedDescription);
		}];
}

int nativeNotificationsBlocked(void) {
	if (!hasBundle()) return 0;
	__block int blocked = 0;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	[UNUserNotificationCenter.currentNotificationCenter getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *s) {
		blocked = s.authorizationStatus == UNAuthorizationStatusDenied;
		dispatch_semaphore_signal(done);
	}];
	dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC));
	return blocked;
}

char *nativeBundleID(void) { return strdup(NSBundle.mainBundle.bundleIdentifier.UTF8String ?: ""); }

int nativeLoginItem(void) {
	if (!hasBundle()) return 0;
	return SMAppService.mainAppService.status == SMAppServiceStatusEnabled;
}

char *nativeSetLoginItem(int on) {
	if (!hasBundle()) return strdup("the app is not running from its bundle");
	NSError *e = nil;
	SMAppService *s = SMAppService.mainAppService;
	BOOL ok = on ? [s registerAndReturnError:&e] : [s unregisterAndReturnError:&e];
	return ok ? NULL : strdup(e.localizedDescription.UTF8String ?: "macOS refused");
}

void nativeCopy(const char *text) {
	NSString *s = @(text);
	dispatch_async(dispatch_get_main_queue(), ^{
		[NSPasteboard.generalPasteboard clearContents];
		[NSPasteboard.generalPasteboard setString:s forType:NSPasteboardTypeString];
	});
}

void nativeOpenURL(const char *url) {
	NSURL *u = [NSURL URLWithString:@(url)];
	dispatch_async(dispatch_get_main_queue(), ^{ if (u) [NSWorkspace.sharedWorkspace openURL:u]; });
}

void nativeReveal(const char *path) {
	NSURL *u = [NSURL fileURLWithPath:@(path)];
	dispatch_async(dispatch_get_main_queue(), ^{ [NSWorkspace.sharedWorkspace activateFileViewerSelectingURLs:@[u]]; });
}
