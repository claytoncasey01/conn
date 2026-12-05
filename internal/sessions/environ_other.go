//go:build !darwin && !linux

package sessions

import (
	"errors"
	"fmt"
)

func environOf(pid int) ([]string, error) {
	return nil, fmt.Errorf("%w: process %d", errEnvironmentUnreadable, pid)
}

var errEnvironmentUnreadable = errors.New("the environment could not be read")
