package app

import (
	"math"

	"github.com/claytoncasey01/conn"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/theme"
	"github.com/claytoncasey01/conn/internal/themes"
)

const modeDark = "dark"

func defaultBackground() pty.RGB {
	return themeBackground(themes.BaseOf(themes.Embedded(conn.Themes())).Fallback, modeDark)
}

func themeBackground(manifest theme.Manifest, mode string) pty.RGB {
	for _, tokens := range manifest.Tokens {
		if tokens.Mode != mode {
			continue
		}

		value, found := tokens.Tokens.Get("bg")
		if !found {
			continue
		}

		colour, read := theme.ParseColor(value)
		if !read {
			continue
		}

		return pty.RGB{
			Red: channel(colour.R, colour.A), Green: channel(colour.G, colour.A),
			Blue: channel(colour.B, colour.A),
		}
	}

	return pty.RGB{Red: 0, Green: 0, Blue: 0}
}

func channel(value, alpha float64) uint8 {
	return uint8(math.Round(math.Max(0, math.Min(math.MaxUint8, value*alpha))))
}
