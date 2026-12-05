#ifndef CONN_TRANSPARENCY_DARWIN_H
#define CONN_TRANSPARENCY_DARWIN_H

#include <stdint.h>

// It runs on the main thread, after connInstallNotify, before the window loads the server's page.
const char *connInstallTransparency(uintptr_t window);

#endif
