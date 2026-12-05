#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

#include "icon_darwin.h"
#include "bridge_darwin.h"
#include "dockicon_darwin.h"
#include "_cgo_export.h"

static NSString *const iconHandlerName = @"connIcon";

// Kept here because WebKit calls back with only its own arguments.
static uintptr_t iconHandle;

static NSString *iconPath(void) {
	return connDockIconPath(NSBundle.mainBundle.bundleIdentifier);
}

static void showSaved(NSString *path) {
	NSImage *image = [[[NSImage alloc] initWithContentsOfFile:path] autorelease];
	NSApp.applicationIconImage = image;
}

static void tellTile(void) {
	NSString *name = connDockIconChanged(NSBundle.mainBundle.bundleIdentifier);
	[NSDistributedNotificationCenter.defaultCenter postNotificationName:name
		object:nil
		userInfo:nil
		deliverImmediately:YES];
}

static NSString *iconField(id body, NSString *key) {
	if (![body isKindOfClass:NSDictionary.class]) {
		return nil;
	}

	id value = ((NSDictionary *)body)[key];
	if (![value isKindOfClass:NSString.class]) {
		return nil;
	}

	return value;
}

typedef void (^IconReply)(id reply, NSString *errorMessage);

static void setIcon(id body, NSString *path, IconReply reply) {
	NSString *encoded = iconField(body, @"png");
	if (encoded == nil) {
		reply(nil, @"an icon needs its png, as a string");
		return;
	}

	// A longer base64 string holds more than Go takes: refuse it before decoding any of it.
	NSUInteger maxCharacters = (connIconMaxBytes() + 2) / 3 * 4;
	if (encoded.length > maxCharacters) {
		reply(nil, @"the icon is too large");
		return;
	}

	NSData *data = [[[NSData alloc] initWithBase64EncodedString:encoded options:0] autorelease];
	if (data == nil) {
		reply(nil, @"the icon is not base64");
		return;
	}

	BOOL written = connIconWrite(iconHandle, (char *)path.UTF8String, (void *)data.bytes,
		data.length);
	if (!written) {
		reply(nil, @"the app refused the icon");
		return;
	}

	showSaved(path);
	tellTile();
	reply(@"set", nil);
}

static void classicIcon(NSString *path, IconReply reply) {
	BOOL removed = connIconRemove(iconHandle, (char *)path.UTF8String);
	if (!removed) {
		reply(nil, @"the app could not remove the icon");
		return;
	}

	showSaved(path);
	tellTile();
	reply(@"classic", nil);
}

@interface ConnIcon : NSObject <WKScriptMessageHandlerWithReply>
@end

@implementation ConnIcon

// replyHandler is called once on every path, as WebKit requires.
- (void)userContentController:(WKUserContentController *)controller
	didReceiveScriptMessage:(WKScriptMessage *)message
	replyHandler:(void (^)(id reply, NSString *errorMessage))replyHandler {
	if (!connMessageFromServer(message)) {
		replyHandler(nil, @"only a page of the server may ask");
		return;
	}

	NSString *path = iconPath();
	if (path == nil) {
		replyHandler(nil, @"the app has no bundle identifier, so its icon cannot change");
		return;
	}

	NSString *kind = iconField(message.body, @"kind");
	if ([kind isEqualToString:@"set"]) {
		setIcon(message.body, path, replyHandler);
	} else if ([kind isEqualToString:@"classic"]) {
		classicIcon(path, replyHandler);
	} else {
		replyHandler(nil, @"the app does not know this request");
	}
}

@end

const char *connInstallIcon(uintptr_t handle, uintptr_t window) {
	@autoreleasepool {
		iconHandle = handle;

		// No bundle identifier (a dev build): nothing for the plug-in to read, so no handler.
		NSString *path = iconPath();
		if (path == nil) {
			return NULL;
		}
		showSaved(path);

		id nativeWindow = (id)window;
		if (nativeWindow == nil || ![nativeWindow respondsToSelector:@selector(webView)]) {
			return "the window has no page to give the handler to";
		}

		WKWebView *webView = [nativeWindow performSelector:@selector(webView)];
		if (webView == nil) {
			return "the window has no page to give the handler to";
		}

		ConnIcon *icon = [ConnIcon new];
		[webView.configuration.userContentController addScriptMessageHandlerWithReply:icon
			contentWorld:WKContentWorld.pageWorld
			name:iconHandlerName];

		return NULL;
	}
}
