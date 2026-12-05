package desk

import (
	"strings"
	"unicode/utf8"
)

const (
	splashOpening = "Opening Conn…"

	// MaxReasonRunes caps the reason a notice gives.
	MaxReasonRunes = 160

	reasonCut = "…"
)

// Notice is what the app says when the login shell's environment could not be read.
func Notice(reason string) string {
	return "Conn could not read your shell's environment (" + shortReason(reason) +
		"), so it is using the app's own: claude, gh and git may not be found."
}

// SplashText is what the window shows while Conn starts.
func SplashText(reason string) string {
	if reason == "" {
		return splashOpening
	}

	return splashOpening + "\n" + Notice(reason)
}

func shortReason(reason string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(reason), "\n")
	line = strings.TrimSpace(line)

	if utf8.RuneCountInString(line) <= MaxReasonRunes {
		return line
	}

	return string([]rune(line)[:MaxReasonRunes]) + reasonCut
}
