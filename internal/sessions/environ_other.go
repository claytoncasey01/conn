//go:build !darwin && !linux

package sessions

import (
	"errors"
	"fmt"
)

// environOf reads no environment on a system where Conn finds no terminal app's ids.
func environOf(pid int) ([]string, error) {
	return nil, fmt.Errorf("%w: process %d", errEnvironmentUnreadable, pid)
}

// errEnvironmentUnreadable is an environment that could not be read as one.
var errEnvironmentUnreadable = errors.New("the environment could not be read")
