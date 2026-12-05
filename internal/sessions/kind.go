package sessions

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Session kinds.
const (
	KindBuild      = "build"
	KindAdhoc      = "adhoc"
	KindReview     = "review"
	KindSelfReview = "selfreview"
)

// KindRules tell the kinds apart: the review name patterns and conn's worktree folder.
type KindRules struct {
	ReviewName  *regexp.Regexp
	SelfName    *regexp.Regexp
	ReviewsRoot string
}

// KindOf is a session's kind; a review name counts only in a worktree under ReviewsRoot.
func KindOf(name string, cwd *string, runKeys map[string]bool, rules KindRules) string {
	if runKeys[name] {
		return KindBuild
	}

	if rules.ReviewName.MatchString(name) {
		if cwd == nil {
			return KindReview
		}

		if strings.HasPrefix(*cwd, rules.ReviewsRoot+string(filepath.Separator)) {
			return KindReview
		}
	}

	if rules.SelfName.MatchString(name) {
		return KindSelfReview
	}

	return KindAdhoc
}

func within(parent, child string) bool {
	parentPath, err := filepath.Abs(parent)
	if err != nil {
		return false
	}

	childPath, err := filepath.Abs(child)
	if err != nil {
		return false
	}

	relative, err := filepath.Rel(parentPath, childPath)
	if err != nil {
		return false
	}

	if relative == "." {
		return true
	}

	if strings.HasPrefix(relative, "..") {
		return false
	}

	return !filepath.IsAbs(relative)
}

// StartedByConn is whether conn itself started a session; a name alone is not proof.
func StartedByConn(kind, cwd, dataDir, runWorktree string) bool {
	if kind == KindBuild {
		if runWorktree == "" {
			return false
		}

		return within(runWorktree, cwd)
	}

	switch kind {
	case KindReview, KindSelfReview:
	default:
		return false
	}

	dataPath, err := filepath.Abs(dataDir)
	if err != nil {
		return false
	}

	cwdPath, err := filepath.Abs(cwd)
	if err != nil {
		return false
	}

	if dataPath == cwdPath {
		return false
	}

	return within(dataDir, cwd)
}
