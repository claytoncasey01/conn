package rex

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	serverProgram = "RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
	appProgram    = "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"
)

// ErrNoProgram is that rex is neither on PATH nor where Rex installs it.
var ErrNoProgram = errors.New(
	"rex is not on PATH or where Rex installs it; set CONN_REX to its path")

// Program is the rex program: a name or path, and where Rex installs it for a name not on PATH.
type Program struct {
	Name      string
	Installed []string
}

// Installed is where Rex keeps rex under home: its server's current copy, then the app's.
// Only Rex's own terminals have that folder on PATH.
func Installed(home string) []string {
	if home == "" {
		return []string{appProgram}
	}

	server := filepath.Join(home, "Library", "Application Support", rexBundleID, serverProgram)

	return []string{server, appProgram}
}

// locate is the file to run for program, looked up again on each call so a later install counts.
func locate(
	program Program, lookPath func(string) (string, error), executable func(string) bool,
) (string, error) {
	if strings.ContainsRune(program.Name, filepath.Separator) {
		return program.Name, nil
	}

	found, err := lookPath(program.Name)
	if err == nil {
		return found, nil
	}

	for _, path := range program.Installed {
		if executable(path) {
			return path, nil
		}
	}

	return "", fmt.Errorf("%w (looked for %q)", ErrNoProgram, program.Name)
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
