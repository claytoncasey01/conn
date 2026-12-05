package main

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include "transparency_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
)

var errTransparency = errors.New("the page will not follow the Mac's Reduce transparency setting")

// It runs on the main thread, after installNotify, whose origin check it uses.
func (s *shell) installTransparency() error {
	window := s.window.NativeWindow()
	if window == nil {
		return fmt.Errorf("%w: the window has not been made", errTransparency)
	}

	// The window is Objective-C's, so its address goes as a number, outside the garbage collector.
	problem := C.connInstallTransparency(C.uintptr_t(uintptr(window)))
	if problem != nil {
		return fmt.Errorf("%w: %s", errTransparency, C.GoString(problem))
	}

	return nil
}
