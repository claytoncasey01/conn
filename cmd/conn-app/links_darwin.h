#ifndef CONN_LINKS_DARWIN_H
#define CONN_LINKS_DARWIN_H

#include <stdint.h>

enum {
	connLinkInApp = 0,
	connLinkBrowser = 1,
	connLinkRefused = 2,
};

// It must run before the first window is made: WebKit reads a delegate's methods when it is set.
const char *connInstallLinks(uintptr_t handle);

#endif
