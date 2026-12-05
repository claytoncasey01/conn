package desk

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
)

// The Dock icon the page draws and sends as a PNG; testdata/app-icon.json pins its limits.
const (
	IconPixels   = 1024
	MaxIconBytes = 4 << 20
)

// ErrIcon is an icon the app will not use; the wrapping error says why.
var ErrIcon = errors.New("the icon cannot be used")

// Icon is data re-encoded as a PNG of IconPixels square, or an error wrapping ErrIcon.
func Icon(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: it is empty", ErrIcon)
	}

	if len(data) > MaxIconBytes {
		return nil, fmt.Errorf("%w: it has %d bytes, over the limit of %d", ErrIcon, len(data),
			MaxIconBytes)
	}

	header, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: it is not a PNG: %w", ErrIcon, err)
	}

	if header.Width != IconPixels || header.Height != IconPixels {
		return nil, fmt.Errorf("%w: it is %dx%d, not %dx%d", ErrIcon, header.Width, header.Height,
			IconPixels, IconPixels)
	}

	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: its pixels cannot be read: %w", ErrIcon, err)
	}

	var encoded bytes.Buffer

	err = png.Encode(&encoded, picture)
	if err != nil {
		return nil, fmt.Errorf("%w: it cannot be written again: %w", ErrIcon, err)
	}

	return encoded.Bytes(), nil
}
