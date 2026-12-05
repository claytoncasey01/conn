package main

import (
	_ "embed"
	"html"
	"strings"
)

const splashTextSlot = "{{TEXT}}"

// The embed directive can fill only a package-level variable, so this is the one.
//
//go:embed splash.html
var splashFile string

// The text is escaped: it can carry a shell's error output.
func splashPage(template, text string) string {
	if strings.Count(template, splashTextSlot) != 1 {
		panic("splash.html must hold " + splashTextSlot + " exactly once")
	}

	return strings.Replace(template, splashTextSlot, html.EscapeString(text), 1)
}
