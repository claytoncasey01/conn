// Package realpath is the one place a path is made comparable, every link followed.
package realpath

import "path/filepath"

// Resolve is the path made absolute with every link followed when it exists.
func Resolve(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		absolute, absErr := filepath.Abs(resolved)
		if absErr == nil {
			return absolute
		}
	}

	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}

	return absolute
}
