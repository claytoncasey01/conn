#ifndef CONN_ICON_DARWIN_H
#define CONN_ICON_DARWIN_H

#include <stdint.h>

// It runs on the main thread, after connInstallNotify, before the window loads the server's page.
const char *connInstallIcon(uintptr_t handle, uintptr_t window);

#endif
