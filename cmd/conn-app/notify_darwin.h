#ifndef CONN_NOTIFY_DARWIN_H
#define CONN_NOTIFY_DARWIN_H

#include <stdbool.h>
#include <stdint.h>

// It runs on the main thread, before the window loads the server's page.
const char *connInstallNotify(uintptr_t handle, uintptr_t window);

#endif
