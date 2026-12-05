package main

/*
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdbool.h>
#include <stddef.h>
#include "icon_darwin.h"
*/
import "C"

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/cgo"
	"unsafe"

	"github.com/claytoncasey01/conn/internal/desk"
)

const iconFolderMode = 0o700

var errIcon = errors.New("the app icon cannot be changed from the page")

// It runs on the main thread, after installNotify, whose origin check it uses.
func (s *shell) installIcon() error {
	window := s.window.NativeWindow()
	if window == nil {
		return fmt.Errorf("%w: the window has not been made", errIcon)
	}

	handle := cgo.NewHandle(s)

	// The window is Objective-C's, so its address goes as a number, outside the garbage collector.
	problem := C.connInstallIcon(C.uintptr_t(handle), C.uintptr_t(uintptr(window)))
	if problem != nil {
		return fmt.Errorf("%w: %s", errIcon, C.GoString(problem))
	}

	return nil
}

//export connIconMaxBytes
func connIconMaxBytes() C.size_t {
	return C.size_t(desk.MaxIconBytes)
}

// The length is checked before the bytes are copied, so a page cannot make the app copy more.
//
//export connIconWrite
func connIconWrite(handle C.uintptr_t, path *C.char, data unsafe.Pointer, length C.size_t) C.bool {
	opened := shellOf(handle)

	if uint64(length) > desk.MaxIconBytes {
		_, _ = fmt.Fprintf(opened.proc.stderr, "conn-app: %v: it has %d bytes, over %d\n",
			desk.ErrIcon, uint64(length), desk.MaxIconBytes)

		return false
	}

	// C.GoBytes would do, but the code cgo generates for it fails the nlreturn lint.
	sent := bytes.Clone(unsafe.Slice((*byte)(data), int(length)))

	icon, err := desk.Icon(sent)
	if err == nil {
		err = writeIcon(C.GoString(path), icon)
	}

	if err != nil {
		_, _ = fmt.Fprintf(opened.proc.stderr, "conn-app: %v\n", err)

		return false
	}

	return true
}

//export connIconRemove
func connIconRemove(handle C.uintptr_t, path *C.char) C.bool {
	opened := shellOf(handle)

	err := os.Remove(C.GoString(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		_, _ = fmt.Fprintf(opened.proc.stderr, "conn-app: removing the app icon: %v\n", err)

		return false
	}

	return true
}

func writeIcon(path string, icon []byte) error {
	folder := filepath.Dir(path)

	err := os.MkdirAll(folder, iconFolderMode)
	if err != nil {
		return fmt.Errorf("making the app icon's folder: %w", err)
	}

	temporary, err := os.CreateTemp(folder, filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("writing the app icon: %w", err)
	}

	// The file is synced before the rename, so a crash leaves the old icon or the new one.
	_, err = temporary.Write(icon)
	if err == nil {
		err = temporary.Sync()
	}

	closeErr := temporary.Close()

	err = errors.Join(err, closeErr)
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}

	if err != nil {
		_ = os.Remove(temporary.Name())

		return fmt.Errorf("writing the app icon: %w", err)
	}

	return nil
}
