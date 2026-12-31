// Package advisor is the choice of the model a session's advisor runs on.
package advisor

import (
	"slices"
	"strings"
)

// The choices: ClaudeCode passes nothing, so the person's own Claude Code setting applies.
const (
	ClaudeCode = "claude-code"
	Fable      = "fable"
	Opus       = "opus"
	Sonnet     = "sonnet"
)

// Default is a fresh install's choice: Claude Code's own, so an upgrade changes no one's sessions.
const Default = ClaudeCode

const settingsFlag = "--settings"

// Choices are the choices, in the order a page lists them.
func Choices() []string { return []string{ClaudeCode, Fable, Opus, Sonnet} }

// IsChoice is whether choice is one of Choices.
func IsChoice(choice string) bool { return slices.Contains(Choices(), choice) }

// List is the choices as a sentence says them: "claude-code, fable, opus or sonnet".
func List() string {
	choices := Choices()
	last := len(choices) - 1

	return strings.Join(choices[:last], ", ") + " or " + choices[last]
}

// MustBe is the refusal of a value that is not a choice: "advisor must be " and the List.
func MustBe() string { return "advisor must be " + List() }

// Of is raw when it is text that is one of Choices, else "" and false.
func Of(raw any) (string, bool) {
	choice, isText := raw.(string)
	if !isText {
		return "", false
	}

	if !IsChoice(choice) {
		return "", false
	}

	return choice, true
}

// Requested is the advisor a start request chose: "" for none, the choice, or false.
func Requested(raw any) (string, bool) {
	if raw == nil {
		return "", true
	}

	return Of(raw)
}

// Or is chosen, or saved (the settings' choice) when chosen is "".
func Or(chosen, saved string) string {
	if chosen == "" {
		return saved
	}

	return chosen
}

// Args are the claude arguments that set the advisor, fixed when a conversation starts.
func Args(choice string) []string { return settingsArgs(advisorSetting(choice)) }

// ArgsNoSuggestions are Args that also turn off the next prompt Claude Code suggests in its input
// box, which reads as text you typed.
func ArgsNoSuggestions(choice string) []string {
	return settingsArgs(append(advisorSetting(choice), `"promptSuggestionEnabled":false`))
}

func advisorSetting(choice string) []string {
	switch choice {
	case ClaudeCode:
		return nil
	case Fable, Opus, Sonnet:
		return []string{`"advisorModel":"` + choice + `"`}
	}

	panic("advisor: its arguments were asked for " + choice + ", which is not a choice")
}

func settingsArgs(members []string) []string {
	if len(members) == 0 {
		return nil
	}

	return []string{settingsFlag, "{" + strings.Join(members, ",") + "}"}
}
