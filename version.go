package conn

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var version string

// Version is the version of this build: a release tag such as "v1.2.3", or "dev".
func Version() string { return strings.TrimSpace(version) }
