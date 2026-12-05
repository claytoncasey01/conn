//go:build darwin || linux

package pty

import "errors"

var errNoListingHere = errors.New("no listing in this test")

func SweepWithoutListing() error {
	return sweepDescriptors(descriptorSources{
		list:  func() ([]string, error) { return nil, errNoListingHere },
		limit: descriptorLimit,
	})
}

func MarkCloseOnExec() error { return markCloseOnExec() }
