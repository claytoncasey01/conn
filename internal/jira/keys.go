// Package jira holds Conn's Jira ticket keys and the helper runs that reach Jira.
package jira

import (
	"regexp"
	"strings"

	"github.com/claytoncasey01/conn/internal/settings"
)

var anyKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}-[0-9]{1,9}$`)

// AnyKey is whether key has the shape of a Jira key of any project.
func AnyKey(key string) bool { return anyKey.MatchString(key) }

// Projects are the configured project keys.
func Projects(current settings.Settings) []string { return current.Atlassian.Jira.Projects }

// On is whether Open work, and everything that depends on Jira, is on.
func On(current settings.Settings) bool {
	if len(current.Repos.Allow) == 0 {
		return false
	}

	if !current.Atlassian.Enabled {
		return false
	}

	return len(Projects(current)) > 0
}

// PatternSource is `^(?:KEY|KEY2)-\d{1,9}$` for the configured projects, "" while Open work is off.
func PatternSource(current settings.Settings) string {
	if !On(current) {
		return ""
	}

	return `^(?:` + strings.Join(Projects(current), "|") + `)-\d{1,9}$`
}

// Pattern is the ticket key pattern for the configured projects, nil while Open work is off.
func Pattern(current settings.Settings) *regexp.Regexp {
	source := PatternSource(current)
	if source == "" {
		return nil
	}

	return regexp.MustCompile(source)
}

// IsKey is whether key is a ticket in one of the configured projects.
func IsKey(current settings.Settings, key string) bool {
	pattern := Pattern(current)
	if pattern == nil {
		return false
	}

	return pattern.MatchString(key)
}

// KeyOf is the key of the Jira ticket a session is named after, or "".
func KeyOf(current settings.Settings, name string) string {
	if IsKey(current, name) {
		return name
	}

	return ""
}
