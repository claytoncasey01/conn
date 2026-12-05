// Objective-C only: the Go files include the C headers, never this one.
#ifndef CONN_BRIDGE_DARWIN_H
#define CONN_BRIDGE_DARWIN_H

#import <WebKit/WebKit.h>

// connMessageFromServer answers only once connInstallNotify has run.
BOOL connMessageFromServer(WKScriptMessage *message);

#endif
