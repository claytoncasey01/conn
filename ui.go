// Package conn holds what the conn binary carries: the page bundle, themes, agents and skills.
package conn

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// UI is the built page bundle, rooted at dist/.
func UI() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}

	return sub
}
