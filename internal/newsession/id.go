package newsession

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	idBytes       = 16
	versionByte   = 6
	variantByte   = 8
	versionRandom = 0x40
	versionMask   = 0x0f
	variantRFC    = 0x80
	variantMask   = 0x3f
)

func groupEnds() []int { return []int{8, 12, 16, 20, 32} }

// NewID is a fresh random UUID, in the lowercase form claude's --session-id takes.
func NewID() (string, error) {
	raw := make([]byte, idBytes)

	_, err := rand.Read(raw)
	if err != nil {
		return "", fmt.Errorf("reading random bytes: %w", err)
	}

	raw[versionByte] = raw[versionByte]&versionMask | versionRandom
	raw[variantByte] = raw[variantByte]&variantMask | variantRFC

	hexed := hex.EncodeToString(raw)
	groups := make([]string, 0, len(groupEnds()))
	start := 0

	for _, end := range groupEnds() {
		groups = append(groups, hexed[start:end])
		start = end
	}

	return strings.Join(groups, "-"), nil
}
