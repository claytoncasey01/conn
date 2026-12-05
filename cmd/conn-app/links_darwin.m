// Wails 3.1 drops new-window links and loads other sites in the window: these answer WebKit.
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>

#include "links_darwin.h"
#include "_cgo_export.h"

// WebKit calls with only the delegate and the navigation, so the shell's handle is kept here.
static uintptr_t linksHandle;

static int linkFollowed(NSURL *url) {
	NSString *text = url.absoluteString;
	if (text == nil) {
		return connLinkRefused;
	}

	return connLinkFollowed(linksHandle, (char *)text.UTF8String);
}

static WKWebView *createWebView(id self, SEL command, WKWebView *webView,
		WKWebViewConfiguration *configuration, WKNavigationAction *action,
		WKWindowFeatures *features) {
	if (linkFollowed(action.request.URL) == connLinkInApp) {
		[webView loadRequest:action.request];
	}

	return nil;
}

// Wails' own loads (wails://localhost/, the splash's blank page) are not moves elsewhere.
static BOOL ownLoad(WKNavigationAction *action) {
	switch (action.navigationType) {
	case WKNavigationTypeReload:
	case WKNavigationTypeBackForward:
		return YES;
	default:
		break;
	}

	NSString *address = action.request.URL.absoluteString;
	if ([address isEqualToString:@"about:blank"]) {
		return YES;
	}

	return [address isEqualToString:@"wails://localhost/"];
}

// decisionHandler is called once on every path, as WebKit requires.
static void decidePolicy(id self, SEL command, WKWebView *webView, WKNavigationAction *action,
		void (^decisionHandler)(WKNavigationActionPolicy)) {
	WKFrameInfo *target = action.targetFrame;
	if (target == nil) {
		decisionHandler(WKNavigationActionPolicyAllow);
		return;
	}

	if (!target.isMainFrame) {
		decisionHandler(WKNavigationActionPolicyAllow);
		return;
	}

	if (ownLoad(action)) {
		decisionHandler(WKNavigationActionPolicyAllow);
		return;
	}

	if (linkFollowed(action.request.URL) == connLinkInApp) {
		decisionHandler(WKNavigationActionPolicyAllow);
		return;
	}

	decisionHandler(WKNavigationActionPolicyCancel);
}

static const char *addMethod(Class class, Protocol *protocol, SEL selector, IMP implementation) {
	struct objc_method_description description =
		protocol_getMethodDescription(protocol, selector, NO, YES);
	if (description.types == NULL) {
		return "WebKit does not declare a method the links need";
	}

	if (!class_addMethod(class, selector, implementation, description.types)) {
		return "Wails' window delegate already has a method the links add";
	}

	return NULL;
}

const char *connInstallLinks(uintptr_t handle) {
	linksHandle = handle;

	Class delegate = NSClassFromString(@"WebviewWindowDelegate");
	if (delegate == nil) {
		return "Wails has no WebviewWindowDelegate class";
	}

	const char *problem = addMethod(delegate, @protocol(WKUIDelegate),
		@selector(webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:),
		(IMP)createWebView);
	if (problem != NULL) {
		return problem;
	}

	return addMethod(delegate, @protocol(WKNavigationDelegate),
		@selector(webView:decidePolicyForNavigationAction:decisionHandler:),
		(IMP)decidePolicy);
}
