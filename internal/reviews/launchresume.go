package reviews

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/sessionarg"
)

const resumeFixedArguments = 8

// ResumeRule is what a launch checks before it resumes a session of one kind.
type ResumeRule struct {
	Claude     string
	Root       string
	Pattern    *regexp.Regexp
	Disallowed []string
	On         func() bool
	Allowed    func(folder string) bool
	Beside     func(name, worktree string) bool
	Launched   func(worktree, name, sessionID string) (string, bool)
}

// ResumeAtLaunch is the session that resumes a review, or false when it may not.
func ResumeAtLaunch(rule ResumeRule, name, worktree, sessionID string) (pty.Spec, bool) {
	if !rule.On() {
		return pty.Spec{}, false
	}

	model, launched := rule.Launched(worktree, name, sessionID)
	if !launched {
		return pty.Spec{}, false
	}

	args, err := ResumeArgs(sessionID, name, model, rule.Pattern, rule.Disallowed)
	if err != nil {
		return pty.Spec{}, false
	}

	if !ownWorktree(rule.Root, worktree) {
		return pty.Spec{}, false
	}

	if !rule.Allowed(worktree) {
		return pty.Spec{}, false
	}

	if rule.Beside(name, worktree) {
		return pty.Spec{}, false
	}

	return ReviewSpec(rule.Claude, args, worktree, name), true
}

// ResumeArgs are the arguments claude resumes a review session with.
func ResumeArgs(sessionID, name, model string, pattern *regexp.Regexp, disallowed []string) (
	[]string, error,
) {
	if !sessionarg.IsSessionID(sessionID) {
		return nil, sessionarg.ErrNotSessionID
	}

	if !pattern.MatchString(name) {
		return nil, errNotReviewName
	}

	if !isModel(model) {
		return nil, errNotModel
	}

	args, err := ruleArgs(disallowed, resumeFixedArguments)
	if err != nil {
		return nil, err
	}

	args = append(args, "--resume", sessionID, "--name", name, "--model", model)

	return append(args, advisor.ArgsNoSuggestions(advisor.ClaudeCode)...), nil
}

// LaunchedIn is the model of the newest open launch of the session, and true.
func LaunchedIn(file *File, worktree, name, sessionID string) (string, bool) {
	model, found := "", false

	for _, key := range file.PRs.Keys() {
		entry, _ := file.PRs.Get(key)

		for _, launch := range entry.Launches {
			if launchedAs(launch, worktree, name, sessionID) {
				model, found = launch.Model, true
			}
		}
	}

	return model, found
}

func launchedAs(launch *Launch, worktree, name, sessionID string) bool {
	if launch.ClosedAt != nil {
		return false
	}

	if launch.Worktree != worktree {
		return false
	}

	if launch.Name != name {
		return false
	}

	if launch.SessionID == nil {
		return true
	}

	return *launch.SessionID == sessionID
}

func ownWorktree(root, worktree string) bool {
	if !filepath.IsAbs(worktree) {
		return false
	}

	if filepath.Clean(worktree) != worktree {
		return false
	}

	parent := filepath.Dir(worktree)
	if filepath.Dir(parent) != root {
		return false
	}

	for _, folder := range []string{root, parent, worktree} {
		if CheckOwnFolder(folder) != nil {
			return false
		}
	}

	info, err := os.Lstat(filepath.Join(worktree, ".git"))
	if err != nil {
		return false
	}

	if info.IsDir() {
		return true
	}

	return info.Mode().IsRegular()
}
