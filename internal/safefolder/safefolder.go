// Package safefolder checks that no other user can change which folder a path names.
package safefolder

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const (
	groupWriteBit = 0o020
	otherWriteBit = 0o002
	rootUID       = 0
	// A path is at most PATH_MAX (4096) bytes, so it has at most 2048 parts.
	maxPathParts = 2048
)

// ErrUnsafe is a folder a session may not start in by its path; each problem wraps it.
var ErrUnsafe = errors.New("unsafe folder")

type pathFacts struct {
	exists     bool
	link       bool
	folder     bool
	owner      uint32
	group      uint32
	groupWrite bool
	otherWrite bool
	sticky     bool
}

func writeProblem(folder string, facts pathFacts, who Person, anyoneMay bool) error {
	if facts.otherWrite {
		if !anyoneMay {
			return fmt.Errorf("%w: other users may write %s: run chmod o-w on it",
				ErrUnsafe, folder)
		}

		if !facts.sticky {
			return fmt.Errorf("%w: other users may write %s: run chmod o-w on it",
				ErrUnsafe, folder)
		}
	}

	if !facts.groupWrite {
		return nil
	}

	if privateGroup(who, facts.group) {
		return nil
	}

	if anyoneMay {
		if facts.sticky {
			return nil
		}
	}

	return fmt.Errorf("%w: %s may be written by its group (%d), which is not your private "+
		"group: run chmod g-w on it, or give it a group only you are in", ErrUnsafe, folder,
		facts.group)
}

func leafProblem(folder string, facts pathFacts, who Person) error {
	problem := shapeProblem(folder, facts)
	if problem != nil {
		return problem
	}

	if int64(facts.owner) != int64(who.uid) {
		return fmt.Errorf("%w: %s belongs to another user", ErrUnsafe, folder)
	}

	return writeProblem(folder, facts, who, false)
}

func ancestorProblem(folder string, facts pathFacts, who Person) error {
	problem := shapeProblem(folder, facts)
	if problem != nil {
		return problem
	}

	if int64(facts.owner) != int64(who.uid) {
		if facts.owner != rootUID {
			return fmt.Errorf("%w: %s belongs to another user", ErrUnsafe, folder)
		}
	}

	return writeProblem(folder, facts, who, true)
}

func shapeProblem(folder string, facts pathFacts) error {
	if !facts.exists {
		return fmt.Errorf("%w: %s does not exist", ErrUnsafe, folder)
	}

	if facts.link {
		return fmt.Errorf("%w: %s is a link: use the folder it points to, or put that folder "+
			"in its place", ErrUnsafe, folder)
	}

	if !facts.folder {
		return fmt.Errorf("%w: %s is not a folder", ErrUnsafe, folder)
	}

	return nil
}

func factsOf(path string) (pathFacts, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return pathFacts{exists: false}, nil
	}

	if err != nil {
		return pathFacts{}, fmt.Errorf("looking at %s: %w", path, err)
	}

	stat, read := info.Sys().(*syscall.Stat_t)
	if !read {
		return pathFacts{}, fmt.Errorf("%w: the owner of %s cannot be read", ErrUnsafe,
			path)
	}

	return pathFacts{
		exists: true, link: info.Mode()&fs.ModeSymlink != 0, folder: info.IsDir(),
		owner: stat.Uid, group: stat.Gid,
		groupWrite: info.Mode().Perm()&groupWriteBit != 0,
		otherWrite: info.Mode().Perm()&otherWriteBit != 0,
		sticky:     info.Mode()&fs.ModeSticky != 0,
	}, nil
}

// Check returns every problem with starting a session in folder by its path, or nil.
func Check(folder string) error {
	return CheckFor(WhoRuns(), folder)
}

// CheckFor is Check for who, read once by the caller (WhoRuns).
func CheckFor(who Person, folder string) error {
	return checkSafeFolder(folder, who, factsOf)
}

func checkSafeFolder(folder string, who Person, look func(string) (pathFacts, error)) error {
	if !filepath.IsAbs(folder) {
		return fmt.Errorf("%w: %s is not an absolute path", ErrUnsafe, folder)
	}

	if filepath.Clean(folder) != folder {
		return fmt.Errorf("%w: %s is not a clean path", ErrUnsafe, folder)
	}

	var problems []error

	current := folder

	for index := range maxPathParts {
		facts, err := look(current)
		if err != nil {
			return err
		}

		problem := ancestorProblem(current, facts, who)
		if index == 0 {
			problem = leafProblem(current, facts, who)
		}

		if problem != nil {
			problems = append(problems, problem)
		}

		parent := filepath.Dir(current)
		if parent == current {
			return errors.Join(problems...)
		}

		current = parent
	}

	return fmt.Errorf("%w: %s has more than %d parts", ErrUnsafe, folder, maxPathParts)
}
