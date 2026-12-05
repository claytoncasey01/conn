// WebKit does not answer the prefers-reduced-transparency media query, so the page is told.
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

#include "transparency_darwin.h"
#include "bridge_darwin.h"

static NSString *const transparencyHandlerName = @"connTransparency";

static NSString *const transparencyKey = @"conn.transparency";

static NSString *const transparencyReduce = @"reduce";
static NSString *const transparencyNormal = @"normal";

static BOOL reduced(void) {
	return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
}

static NSString *markScript(BOOL reduce, NSString *stamp) {
	return [NSString stringWithFormat:
		@"(function () {"
		@"  var root = document.documentElement;"
		@"  if (%@) root.setAttribute('data-transparency', 'reduce');"
		@"  else root.removeAttribute('data-transparency');"
		@"  try { localStorage.setItem('%@', '%@ %@'); } catch (e) {}"
		@"})();",
		reduce ? @"true" : @"false", transparencyKey, stamp,
		reduce ? transparencyReduce : transparencyNormal];
}

static NSString *startScript(BOOL launched, NSString *stamp) {
	return [NSString stringWithFormat:
		@"(function () {"
		@"  var root = document.documentElement;"
		@"  var stamp = '%@ ';"
		@"  var mark = function (reduce) {"
		@"    if (reduce) root.setAttribute('data-transparency', 'reduce');"
		@"    else root.removeAttribute('data-transparency');"
		@"  };"
		@"  var kept = null;"
		@"  try { kept = localStorage.getItem('%@'); } catch (e) {}"
		@"  var heard = kept && kept.indexOf(stamp) === 0 ? kept.slice(stamp.length) : null;"
		@"  mark(heard === '%@' || heard === '%@' ? heard === '%@' : %@);"
		@"  var handlers = window.webkit && window.webkit.messageHandlers;"
		@"  var ask = handlers && handlers.%@;"
		@"  if (!ask) return;"
		@"  ask.postMessage(null).then(function (answer) {"
		@"    mark(answer === '%@');"
		@"    try { localStorage.setItem('%@', stamp + answer); } catch (e) {}"
		@"  }, function () {});"
		@"})();",
		stamp, transparencyKey, transparencyReduce, transparencyNormal, transparencyReduce,
		launched ? @"true" : @"false", transparencyHandlerName, transparencyReduce, transparencyKey];
}

@interface ConnTransparency : NSObject <WKScriptMessageHandlerWithReply>
@property(nonatomic, assign) WKWebView *webView;
// localStorage outlives the app, so a stamp tells this launch's kept setting from an earlier one's.
@property(nonatomic, retain) NSString *stamp;
@end

@implementation ConnTransparency

// replyHandler is called once on every path, as WebKit requires.
- (void)userContentController:(WKUserContentController *)controller
	didReceiveScriptMessage:(WKScriptMessage *)message
	replyHandler:(void (^)(id reply, NSString *errorMessage))replyHandler {
	if (!connMessageFromServer(message)) {
		replyHandler(nil, @"only a page of the server may ask");
		return;
	}

	replyHandler(reduced() ? transparencyReduce : transparencyNormal, nil);
}

// WebKit must be called on the main thread, where NSWorkspace posts.
- (void)displayOptionsChanged:(NSNotification *)notification {
	[self.webView evaluateJavaScript:markScript(reduced(), self.stamp) completionHandler:nil];
}

@end

const char *connInstallTransparency(uintptr_t window) {
	@autoreleasepool {
		id nativeWindow = (id)window;
		if (nativeWindow == nil || ![nativeWindow respondsToSelector:@selector(webView)]) {
			return "the window has no page to tell";
		}

		WKWebView *webView = [nativeWindow performSelector:@selector(webView)];
		if (webView == nil) {
			return "the window has no page to tell";
		}

		ConnTransparency *transparency = [ConnTransparency new];
		transparency.webView = webView;
		transparency.stamp = NSProcessInfo.processInfo.globallyUniqueString;

		WKUserContentController *controller = webView.configuration.userContentController;
		[controller addScriptMessageHandlerWithReply:transparency
			contentWorld:WKContentWorld.pageWorld
			name:transparencyHandlerName];

		WKUserScript *start = [[[WKUserScript alloc] initWithSource:startScript(reduced(), transparency.stamp)
			injectionTime:WKUserScriptInjectionTimeAtDocumentStart
			forMainFrameOnly:YES] autorelease];
		[controller addUserScript:start];

		[NSWorkspace.sharedWorkspace.notificationCenter addObserver:transparency
			selector:@selector(displayOptionsChanged:)
			name:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification
			object:nil];

		return NULL;
	}
}
