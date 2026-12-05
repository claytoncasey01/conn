package shellenv

import (
	"context"
	"time"
)

const Marker = marker

const MarkerEnd = markerEnd

const MaxOutputBytes = maxOutputBytes

const Script = script

func LoadWith(
	ctx context.Context, shell, exe string, base []string, limit time.Duration,
) ([]string, error) {
	return loadWith(ctx, shell, exe, base, limit)
}

func Parse(output []byte) ([]string, error) {
	return parse(output)
}

func Merge(base, fromShell []string) []string {
	return merge(base, fromShell)
}

func Args() []string {
	return loginShellArgs()
}
