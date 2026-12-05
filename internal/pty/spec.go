package pty

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
)

func childSpec(requested Spec) (Spec, error) {
	spec := Spec{
		Argv: slices.Clone(requested.Argv),
		Dir:  requested.Dir,
		Env:  ChildEnv(requested.Env),
		Name: requested.Name,
	}

	err := checkSpec(spec)
	if err != nil {
		return Spec{}, err
	}

	return spec, nil
}

// checkSpec returns every problem with spec; none quotes its values, which may be private.
func checkSpec(spec Spec) error {
	var problems []error

	problems = append(problems, checkArgv(spec.Argv)...)

	if !filepath.IsAbs(spec.Dir) {
		problems = append(problems, fmt.Errorf("%w: the folder must be an absolute path",
			ErrInvalidSpec))
	}

	if spec.Name == "" {
		problems = append(problems, fmt.Errorf("%w: the name is empty; give the session a name",
			ErrInvalidSpec))
	}

	if len(spec.Name) > maxNameBytes {
		problems = append(problems, fmt.Errorf("%w: the name is %d bytes, more than %d",
			ErrInvalidSpec, len(spec.Name), maxNameBytes))
	}

	if len(spec.Env) > maxEnvironmentEntries {
		problems = append(problems, fmt.Errorf("%w: the environment has %d entries, more than %d",
			ErrInvalidSpec, len(spec.Env), maxEnvironmentEntries))
	}

	return errors.Join(problems...)
}

func checkArgv(argv []string) []error {
	if len(argv) == 0 {
		return []error{fmt.Errorf("%w: argv is empty; give the program's absolute path first",
			ErrInvalidSpec)}
	}

	var problems []error

	if len(argv) > maxArguments {
		problems = append(problems, fmt.Errorf("%w: argv has %d entries, more than %d",
			ErrInvalidSpec, len(argv), maxArguments))
	}

	// An absolute path is run as it is: no PATH lookup can swap in another program.
	if !filepath.IsAbs(argv[0]) {
		problems = append(problems, fmt.Errorf("%w: the program must be an absolute path",
			ErrInvalidSpec))
	}

	return problems
}

func newID() (ID, error) {
	raw := make([]byte, idBytes)

	_, err := rand.Read(raw)
	if err != nil {
		return "", fmt.Errorf("making a session id: %w", err)
	}

	return ID(hex.EncodeToString(raw)), nil
}

// ParseID is the ID text names, or ErrInvalidID, which never quotes the text.
func ParseID(text string) (ID, error) {
	if len(text) != hex.EncodedLen(idBytes) {
		return "", ErrInvalidID
	}

	for _, char := range []byte(text) {
		if !lowerHex(char) {
			return "", ErrInvalidID
		}
	}

	return ID(text), nil
}

func lowerHex(char byte) bool {
	if char >= '0' {
		if char <= '9' {
			return true
		}
	}

	if char >= 'a' {
		return char <= 'f'
	}

	return false
}
