// Package secret is the per-launch secret every /api request must carry.
package secret

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
)

const (
	// Header is the request header the secret travels in.
	Header = "Authorization"
	// Scheme is the Authorization scheme: the header is "Bearer <secret>".
	Scheme = "Bearer"

	bytesCount = 32
	textLength = 43
	mark       = "[secret]"
)

// ErrNotSecret is text that is not a secret's: the wrong length or not unpadded base64url.
var ErrNotSecret = errors.New("not a conn secret")

// Secret is one launch's secret; fmt prints one held in an unexported field as itself.
type Secret struct {
	text string
}

// New is a fresh secret from crypto/rand.
func New() (Secret, error) {
	raw := make([]byte, bytesCount)

	_, err := rand.Read(raw)
	if err != nil {
		return Secret{}, fmt.Errorf("making the secret: %w", err)
	}

	return Secret{text: base64.RawURLEncoding.EncodeToString(raw)}, nil
}

// Parse is the secret text names: unpadded base64url of exactly bytesCount bytes.
func Parse(text string) (Secret, error) {
	if len(text) != textLength {
		return Secret{}, ErrNotSecret
	}

	raw, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil {
		return Secret{}, ErrNotSecret
	}

	if len(raw) != bytesCount {
		return Secret{}, ErrNotSecret
	}

	return Secret{text: text}, nil
}

// String is the secret's text, for the one place that hands it on.
func (s Secret) String() string { return s.text }

// IsZero says whether s is no secret.
func (s Secret) IsZero() bool { return s.text == "" }

// Matches says, in time that does not depend on where they differ, whether presented is the secret.
func (s Secret) Matches(presented string) bool {
	if s.IsZero() {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(presented), []byte(s.text)) == 1
}

// Authorization is the value of the Header that carries s.
func (s Secret) Authorization() string { return Scheme + " " + s.text }

// Format prints the mark for every verb, so fmt never shows the secret.
func (s Secret) Format(state fmt.State, _ rune) {
	_, _ = state.Write([]byte(mark))
}

// LogValue logs the mark, so slog never shows the secret.
func (s Secret) LogValue() slog.Value { return slog.StringValue(mark) }
