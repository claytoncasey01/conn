package conn

import (
	"embed"
	"io/fs"
)

//go:embed themes/*/theme.json themes/*/theme.css
var builtinThemes embed.FS

// Themes is the built-in theme folders, rooted at themes/.
func Themes() fs.FS {
	sub, err := fs.Sub(builtinThemes, "themes")
	if err != nil {
		panic(err)
	}

	return sub
}
