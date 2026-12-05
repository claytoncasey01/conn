// Included by the app and its Dock tile plug-in, so both read one file. Objective-C only.
#ifndef CONN_DOCKICON_DARWIN_H
#define CONN_DOCKICON_DARWIN_H

#import <Foundation/Foundation.h>

// A copy of the app built with another identifier keeps its own icon.
static inline NSString *connDockIconPath(NSString *bundleIdentifier) {
	if (bundleIdentifier.length == 0) {
		return nil;
	}

	NSString *support = [NSSearchPathForDirectoriesInDomains(NSApplicationSupportDirectory,
		NSUserDomainMask, YES) firstObject];
	if (support == nil) {
		return nil;
	}

	return [[support stringByAppendingPathComponent:bundleIdentifier]
		stringByAppendingPathComponent:@"DockIcon.png"];
}

static inline NSString *connDockIconChanged(NSString *bundleIdentifier) {
	return [bundleIdentifier stringByAppendingString:@".dock-icon-changed"];
}

#endif
