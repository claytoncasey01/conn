// Package terminal says whether an output stream is a terminal, where Conn prints its secret.
package terminal

import "os"

// Is says whether file is a character device, so nothing printed there is kept.
func Is(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}

	return info.Mode()&os.ModeCharDevice != 0
}
