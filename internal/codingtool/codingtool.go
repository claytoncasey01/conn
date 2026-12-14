// Package codingtool names the AI coding tools besides Claude Code that Conn lists from terminals.
package codingtool

import "slices"

// The app names each tool reports to its terminal (OSC 7501).
const (
	Codex       = "codex"
	Antigravity = "antigravity"
	OpenCode    = "opencode"
)

// Listed is every tool Conn lists, by the app name it reports.
func Listed() []string { return []string{Codex, Antigravity, OpenCode} }

// IsListed says whether app is a tool Conn lists.
func IsListed(app string) bool { return slices.Contains(Listed(), app) }
