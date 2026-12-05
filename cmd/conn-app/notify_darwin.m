// WebKit answers the Web Notification API with "denied" and never asks macOS, so alerts come here.
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <UserNotifications/UserNotifications.h>

#include "notify_darwin.h"
#include "bridge_darwin.h"
#include "_cgo_export.h"

static NSString *const handlerName = @"connNotify";

static NSString *const permissionDefault = @"default";
static NSString *const permissionGranted = @"granted";
static NSString *const permissionDenied = @"denied";
static NSString *const permissionUnavailable = @"unavailable";

static NSString *const hrefKey = @"href";

// href is passed as an argument, never written into the script.
static NSString *const clickScript =
	@"window.dispatchEvent(new CustomEvent('conn-notification-click', { detail: href }))";

static NSString *const settingsAddress =
	@"x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=";

// Kept here because WebKit and the notification center call back with only their own arguments.
static uintptr_t notifyHandle;

static WKWebView *notifyWebView;

// Set when macOS refuses the ask: the status stays "not determined", a dead button.
static BOOL notAllowedHere;

// UNUserNotificationCenter needs a bundle identifier and throws without one.
static BOOL hasBundle(void) {
	return NSBundle.mainBundle.bundleIdentifier != nil;
}

static NSString *stringField(id body, NSString *key) {
	if (![body isKindOfClass:NSDictionary.class]) {
		return nil;
	}

	id value = ((NSDictionary *)body)[key];
	if (![value isKindOfClass:NSString.class]) {
		return nil;
	}

	return value;
}

static NSString *originOf(WKSecurityOrigin *origin) {
	if (origin.port == 0) {
		return [NSString stringWithFormat:@"%@://%@/", origin.protocol, origin.host];
	}

	return [NSString stringWithFormat:@"%@://%@:%ld/", origin.protocol, origin.host,
		(long)origin.port];
}

BOOL connMessageFromServer(WKScriptMessage *message) {
	if (!message.frameInfo.isMainFrame) {
		return NO;
	}

	NSString *origin = originOf(message.frameInfo.securityOrigin);

	return connNotifyFromServer(notifyHandle, (char *)origin.UTF8String);
}

static NSString *permissionOf(UNAuthorizationStatus status) {
	switch (status) {
	case UNAuthorizationStatusNotDetermined:
		return notAllowedHere ? permissionUnavailable : permissionDefault;
	case UNAuthorizationStatusDenied:
		return permissionDenied;
	case UNAuthorizationStatusAuthorized:
	case UNAuthorizationStatusProvisional:
		return permissionGranted;
	default:
		return permissionUnavailable;
	}
}

typedef void (^Reply)(id reply, NSString *errorMessage);

static void replyStatus(Reply reply) {
	if (!hasBundle()) {
		reply(permissionUnavailable, nil);
		return;
	}

	[UNUserNotificationCenter.currentNotificationCenter
		getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
			UNAuthorizationStatus status = settings.authorizationStatus;
			dispatch_async(dispatch_get_main_queue(), ^{
				reply(permissionOf(status), nil);
			});
		}];
}

static void request(Reply reply) {
	if (!hasBundle()) {
		reply(permissionUnavailable, nil);
		return;
	}

	UNAuthorizationOptions options = UNAuthorizationOptionAlert | UNAuthorizationOptionSound;
	[UNUserNotificationCenter.currentNotificationCenter
		requestAuthorizationWithOptions:options
		completionHandler:^(BOOL granted, NSError *error) {
			BOOL refused = [error.domain isEqualToString:UNErrorDomain] &&
				error.code == UNErrorCodeNotificationsNotAllowed;
			dispatch_async(dispatch_get_main_queue(), ^{
				if (refused) {
					notAllowedHere = YES;
				}

				replyStatus(reply);
			});
		}];
}

static void show(id body, Reply reply) {
	NSString *title = stringField(body, @"title");
	NSString *text = stringField(body, @"body");
	NSString *tag = stringField(body, @"tag");
	NSString *href = stringField(body, hrefKey);
	if (title == nil || text == nil || tag == nil || href == nil) {
		reply(nil, @"a notification needs a title, body, tag and href, each a string");
		return;
	}

	if (!hasBundle()) {
		reply(nil, @"notifications are unavailable");
		return;
	}

	BOOL allowed = connNotificationAllowed(notifyHandle, (char *)title.UTF8String,
		(char *)text.UTF8String, (char *)tag.UTF8String, (char *)href.UTF8String);
	if (!allowed) {
		reply(nil, @"the app refused the notification");
		return;
	}

	UNMutableNotificationContent *content = [[UNMutableNotificationContent new] autorelease];
	content.title = title;
	content.body = text;
	content.sound = UNNotificationSound.defaultSound;
	content.userInfo = @{hrefKey : href};

	// The tag is the identifier, so a later notification with the same tag replaces the earlier.
	UNNotificationRequest *notification =
		[UNNotificationRequest requestWithIdentifier:tag content:content trigger:nil];
	[UNUserNotificationCenter.currentNotificationCenter addNotificationRequest:notification
		withCompletionHandler:^(NSError *error) {
			NSString *problem = error.localizedDescription;
			dispatch_async(dispatch_get_main_queue(), ^{
				if (problem != nil) {
					reply(nil, problem);
					return;
				}

				reply(@"shown", nil);
			});
		}];
}

static void openSettings(Reply reply) {
	NSString *bundle = NSBundle.mainBundle.bundleIdentifier ?: @"";
	NSString *address = [settingsAddress stringByAppendingString:bundle];
	[NSWorkspace.sharedWorkspace openURL:[NSURL URLWithString:address]];
	reply(@"opened", nil);
}

@interface ConnNotify : NSObject <WKScriptMessageHandlerWithReply, UNUserNotificationCenterDelegate>
@end

@implementation ConnNotify

// replyHandler is called once on every path, as WebKit requires.
- (void)userContentController:(WKUserContentController *)controller
	didReceiveScriptMessage:(WKScriptMessage *)message
	replyHandler:(void (^)(id reply, NSString *errorMessage))replyHandler {
	if (!connMessageFromServer(message)) {
		replyHandler(nil, @"only a page of the server may ask");
		return;
	}

	NSString *kind = stringField(message.body, @"kind");
	if ([kind isEqualToString:@"status"]) {
		replyStatus(replyHandler);
	} else if ([kind isEqualToString:@"request"]) {
		request(replyHandler);
	} else if ([kind isEqualToString:@"show"]) {
		show(message.body, replyHandler);
	} else if ([kind isEqualToString:@"settings"]) {
		openSettings(replyHandler);
	} else {
		replyHandler(nil, @"the app does not know this request");
	}
}

// The app may be in front with its window hidden, so a notification is shown even then.
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
	willPresentNotification:(UNNotification *)notification
	withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
	completionHandler(UNNotificationPresentationOptionBanner |
		UNNotificationPresentationOptionList | UNNotificationPresentationOptionSound);
}

// The notification center does not say which thread it calls this on; WebKit needs the main one.
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
	didReceiveNotificationResponse:(UNNotificationResponse *)response
	withCompletionHandler:(void (^)(void))completionHandler {
	if (![response.actionIdentifier isEqualToString:UNNotificationDefaultActionIdentifier]) {
		completionHandler();
		return;
	}

	connNotificationClicked(notifyHandle);

	NSString *href = stringField(response.notification.request.content.userInfo, hrefKey);
	if (href != nil) {
		dispatch_async(dispatch_get_main_queue(), ^{
			if (notifyWebView == nil) {
				return;
			}

			[notifyWebView callAsyncJavaScript:clickScript
				arguments:@{hrefKey : href}
				inFrame:nil
				inContentWorld:WKContentWorld.pageWorld
				completionHandler:nil];
		});
	}

	completionHandler();
}

@end

const char *connInstallNotify(uintptr_t handle, uintptr_t window) {
	@autoreleasepool {
		notifyHandle = handle;

		id nativeWindow = (id)window;
		if (nativeWindow == nil || ![nativeWindow respondsToSelector:@selector(webView)]) {
			return "the window has no page to give the handler to";
		}

		WKWebView *webView = [nativeWindow performSelector:@selector(webView)];
		if (webView == nil) {
			return "the window has no page to give the handler to";
		}

		notifyWebView = [webView retain];

		// WebKit suspends a page after its window is hidden, and a suspended page raises no alert.
		if (@available(macOS 14.0, *)) {
			webView.configuration.preferences.inactiveSchedulingPolicy =
				WKInactiveSchedulingPolicyNone;
		}

		ConnNotify *notify = [ConnNotify new];
		[webView.configuration.userContentController addScriptMessageHandlerWithReply:notify
			contentWorld:WKContentWorld.pageWorld
			name:handlerName];

		if (hasBundle()) {
			UNUserNotificationCenter.currentNotificationCenter.delegate = notify;
		}

		return NULL;
	}
}
