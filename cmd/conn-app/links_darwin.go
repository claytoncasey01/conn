package main

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include "links_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime/cgo"

	"github.com/claytoncasey01/conn/internal/desk"
)

var errLinks = errors.New("links in the window will not open")

// It must run before the window is made; the Objective-C side keeps the handle for good.
func (s *shell) installLinks() error {
	handle := cgo.NewHandle(s)

	problem := C.connInstallLinks(C.uintptr_t(handle))
	if problem != nil {
		return fmt.Errorf("%w: %s", errLinks, C.GoString(problem))
	}

	return nil
}

// WebKit calls it on the main thread, so it never waits: the browser opens on its own goroutine.
//
//export connLinkFollowed
func connLinkFollowed(handle C.uintptr_t, rawURL *C.char) C.int {
	opened, isShell := cgo.Handle(handle).Value().(*shell)
	if !isShell {
		panic("connLinkFollowed: the handle is not the shell's")
	}

	link := C.GoString(rawURL)

	switch desk.LinkTarget(link, opened.shownURL()) {
	case desk.LinkInApp:
		return C.connLinkInApp
	case desk.LinkBrowser:
		go opened.openInBrowser(link)

		return C.connLinkBrowser
	case desk.LinkRefused:
		return C.connLinkRefused
	}

	panic("connLinkFollowed: LinkTarget gave a Link this switch does not know")
}

func (s *shell) openInBrowser(link string) {
	err := s.app.Browser.OpenURL(link)
	if err != nil {
		_, _ = fmt.Fprintf(s.proc.stderr, "conn-app: opening a link in the browser: %v\n", err)
	}
}
