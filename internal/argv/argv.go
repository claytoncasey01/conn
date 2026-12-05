// Package argv writes a program's arguments as one shell line; it is the only code that quotes.
package argv

import (
	"strings"
	"unicode/utf8"
)

const plainCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./:@+,-"

const (
	c0End        = 0x20
	del          = 0x7f
	c1First      = 0x80
	c1Last       = 0x9f
	bidiControls = "\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069"
)

// ShellLine is words as one line a shell reads back as those words; fish needs backslashes escaped.
func ShellLine(words []string) string {
	quoted := make([]string, 0, len(words))

	for _, word := range words {
		quoted = append(quoted, shellWord(word))
	}

	return strings.Join(quoted, " ")
}

func shellWord(word string) string {
	if word == "" {
		return "''"
	}

	if plain(word) {
		return word
	}

	var line strings.Builder

	line.WriteByte('\'')

	for index := range len(word) {
		switch word[index] {
		case '\'':
			line.WriteString(`'\''`)
		case '\\':
			line.WriteString(`'\\'`)
		default:
			line.WriteByte(word[index])
		}
	}

	line.WriteByte('\'')

	return line.String()
}

func plain(word string) bool {
	for index := range len(word) {
		if strings.IndexByte(plainCharacters, word[index]) < 0 {
			return false
		}
	}

	return true
}

// Pastable is whether text is valid UTF-8 with no control character.
func Pastable(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}

	for _, char := range text {
		if Control(char) {
			return false
		}
	}

	return true
}

// Control is whether char is a C0, DEL, C1 or bidirectional control character.
func Control(char rune) bool {
	if char < c0End {
		return true
	}

	if char == del {
		return true
	}

	if char >= c1First {
		if char <= c1Last {
			return true
		}
	}

	return strings.ContainsRune(bidiControls, char)
}

const (
	printableFirst = 0x20
	printableLast  = 0x7e
)

// PastableLine is whether line is printable ASCII: readline reads other bytes as keys.
func PastableLine(line string) bool {
	for index := range len(line) {
		if line[index] < printableFirst {
			return false
		}

		if line[index] > printableLast {
			return false
		}
	}

	return true
}

type invisibleRange struct{ first, last rune }

// Invisible is whether char draws nothing, but the joiners and U+FE0F that emoji use.
func Invisible(char rune) bool {
	ranges := [...]invisibleRange{
		{0x00ad, 0x00ad},
		{0x034f, 0x034f},
		{0x115f, 0x1160},
		{0x180e, 0x180e},
		{0x200b, 0x200b},
		{0x2060, 0x2064},
		{0x3164, 0x3164},
		{0xfe00, 0xfe0e},
		{0xfeff, 0xfeff},
		{0xffa0, 0xffa0},
		{0xe0000, 0xe007f},
		{0xe0100, 0xe01ef},
	}

	for _, each := range ranges {
		if char < each.first {
			continue
		}

		if char <= each.last {
			return true
		}
	}

	return false
}
