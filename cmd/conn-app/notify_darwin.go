package main

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework UserNotifications
#include <stdbool.h>
#include "notify_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime/cgo"

	"github.com/claytoncasey01/conn/internal/desk"
)

var errNotify = errors.New("notifications from the page will not work")

// It runs on the main thread, after the window exists and before it loads the server's page.
func (s *shell) installNotify() error {
	window := s.window.NativeWindow()
	if window == nil {
		return fmt.Errorf("%w: the window has not been made", errNotify)
	}

	handle := cgo.NewHandle(s)

	// The window is Objective-C's, so its address goes as a number, outside the garbage collector.
	problem := C.connInstallNotify(C.uintptr_t(handle), C.uintptr_t(uintptr(window)))
	if problem != nil {
		return fmt.Errorf("%w: %s", errNotify, C.GoString(problem))
	}

	return nil
}

// A page of the server the window shows may use the bridge; the splash and other pages may not.
//
//export connNotifyFromServer
func connNotifyFromServer(handle C.uintptr_t, origin *C.char) C.bool {
	opened := shellOf(handle)

	return desk.LinkTarget(C.GoString(origin), opened.shownURL()) == desk.LinkInApp
}

// It never prints the notification's text.
//
//export connNotificationAllowed
func connNotificationAllowed(handle C.uintptr_t, title, body, tag, href *C.char) C.bool {
	opened := shellOf(handle)

	err := desk.CheckNotification(desk.Notification{
		Title: C.GoString(title),
		Body:  C.GoString(body),
		Tag:   C.GoString(tag),
		Href:  C.GoString(href),
	})
	if err != nil {
		_, _ = fmt.Fprintf(opened.proc.stderr, "conn-app: %v\n", err)

		return false
	}

	return true
}

// It is called on the main thread, which showing the app waits for, so it shows on a goroutine.
//
//export connNotificationClicked
func connNotificationClicked(handle C.uintptr_t) {
	opened := shellOf(handle)

	go opened.showWindow()
}

func shellOf(handle C.uintptr_t) *shell {
	opened, isShell := cgo.Handle(handle).Value().(*shell)
	if !isShell {
		panic("notify: the handle is not the shell's")
	}

	return opened
}
