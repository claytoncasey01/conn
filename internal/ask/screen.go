// Package ask reads what a waiting session's terminal screen asks.
package ask

import (
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/js"
)

// What a terminal screen shows at the bottom.
const (
	PromptEmpty = "empty"
	PromptDraft = "draft"
	PromptNone  = "none"
)

const (
	minRule       = 10
	ruleChar      = '─'
	dottedChar    = '╌'
	tryPrefix     = `Try "`
	tryMinLen     = len(tryPrefix) + 1
	inputChar     = '❯'
	inputCharText = ">"
)

// PromptState is what a screen's bottom shows: an empty input box, a draft, or neither.
func PromptState(screen string) string {
	text, found := PromptText(screen)
	if !found {
		return PromptNone
	}

	if text == "" {
		return PromptEmpty
	}

	// Greyed placeholder text reads as text on a plain screen; other ghost text counts as a draft.
	if placeholder(text) {
		return PromptEmpty
	}

	return PromptDraft
}

// PromptText is the text on the first line of Claude's input box, and false when there is none.
func PromptText(screen string) (string, bool) {
	lines := strings.Split(screen, "\n")
	input := -1

	for index, line := range slices.Backward(lines) {
		if inputLine(line) {
			input = index

			break
		}
	}

	if input < 1 {
		return "", false
	}

	if !screenRule(lines[input-1]) {
		return "", false
	}

	return js.Trim(afterInput(lines[input])), true
}

// OwnsTerminal is whether `ps -o stat=` shows a process in the foreground (+), not stopped (T).
func OwnsTerminal(stat string) bool {
	if !strings.Contains(stat, "+") {
		return false
	}

	return !strings.Contains(stat, "T")
}

func trimSpace(text string) string { return strings.TrimLeftFunc(text, js.IsSpace) }

func inputLine(line string) bool {
	rest := trimSpace(line)
	if strings.HasPrefix(rest, inputCharText) {
		return true
	}

	first, _ := utf8.DecodeRuneInString(rest)

	return first == inputChar
}

func afterInput(line string) string {
	rest := trimSpace(line)

	first, size := utf8.DecodeRuneInString(rest)
	if first != inputChar {
		if !strings.HasPrefix(rest, inputCharText) {
			return line
		}
	}

	return oneSpace(rest[size:])
}

func oneSpace(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}

	if js.IsSpace(first) {
		return text[size:]
	}

	return text
}

func screenRule(line string) bool { return leadingRun(trimSpace(line), ruleChar) >= minRule }

func leadingRun(text string, char rune) int {
	count := 0

	for _, current := range text {
		if current != char {
			break
		}

		count++
	}

	return count
}

func placeholder(text string) bool {
	if len(text) < tryMinLen {
		return false
	}

	if !strings.HasPrefix(text, tryPrefix) {
		return false
	}

	if !strings.HasSuffix(text, `"`) {
		return false
	}

	return !strings.ContainsFunc(text, lineTerminator)
}

func lineTerminator(char rune) bool {
	switch char {
	case '\n', '\r', ' ', ' ':
		return true
	}

	return false
}

func unitIndex(text string, match func(rune) bool) int {
	units := 0

	for _, char := range text {
		if match(char) {
			return units
		}

		units += utf16.RuneLen(char)
	}

	return -1
}

// ScreenText is a screen's lines joined by newlines, as `cmux read-screen` gives them.
func ScreenText(lines []string) string { return strings.Join(lines, "\n") }
