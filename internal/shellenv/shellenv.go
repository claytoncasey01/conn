// Package shellenv reads the user's whole environment from their login shell.
package shellenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/run"
)

const (
	timeout = 10 * time.Second

	maxOutputBytes = 1 << 20

	marker = "\x00CONN-ENV\x00"

	markerEnd = "\x00CONN-ENV-END\x00"

	// The path goes in a variable, not the script, so quoting is the same in fish, zsh and bash.
	exeVariable = "CONN_ENV_EXE"

	script = `"$` + exeVariable + `" --print-env`
)

// The reasons Load gives when the shell's environment could not be read.
var (
	ErrNoEnvironment  = errors.New("printed no environment")
	ErrOutputTooLarge = errors.New("printed too much")
	ErrTimedOut       = errors.New("timed out")
	ErrShellFailed    = errors.New("failed")
)

// Print writes what the app prints for --print-env: a marker, NUL-ended entries, an end marker.
func Print(out io.Writer, environ []string) error {
	_, err := io.WriteString(out, marker)
	if err != nil {
		return fmt.Errorf("writing the marker: %w", err)
	}

	for _, entry := range environ {
		if !isEntry(entry) {
			continue
		}

		_, err = io.WriteString(out, entry+"\x00")
		if err != nil {
			return fmt.Errorf("writing an entry: %w", err)
		}
	}

	_, err = io.WriteString(out, markerEnd)
	if err != nil {
		return fmt.Errorf("writing the end marker: %w", err)
	}

	return nil
}

func parse(output []byte) ([]string, error) {
	_, after, found := bytes.Cut(output, []byte(marker))
	if !found {
		return nil, ErrNoEnvironment
	}

	between, _, found := bytes.Cut(after, []byte(markerEnd))
	if !found {
		return nil, ErrNoEnvironment
	}

	terminated := between[:max(bytes.LastIndexByte(between, 0), 0)]
	entries := make([]string, 0)

	for raw := range bytes.SplitSeq(terminated, []byte{0}) {
		entry := string(raw)
		if isEntry(entry) {
			entries = append(entries, entry)
		}
	}

	return entries, nil
}

func isEntry(entry string) bool {
	return strings.Index(entry, "=") > 0
}

func merge(base, fromShell []string) []string {
	merged := slices.Clone(base)
	places := make(map[string]int, len(base)+len(fromShell))

	for place, entry := range merged {
		places[name(entry)] = place
	}

	for _, entry := range fromShell {
		place, found := places[name(entry)]
		if found {
			merged[place] = entry

			continue
		}

		places[name(entry)] = len(merged)
		merged = append(merged, entry)
	}

	return merged
}

func withoutExeVariable(entries []string) []string {
	return slices.DeleteFunc(entries, func(entry string) bool {
		return name(entry) == exeVariable
	})
}

func name(entry string) string {
	before, _, _ := strings.Cut(entry, "=")

	return before
}

func loginShellArgs() []string {
	return []string{"-l", "-i", "-c", script}
}

// Load returns base with the environment a login shell prints merged over it.
func Load(ctx context.Context, shell, exe string, base []string) ([]string, error) {
	return loadWith(ctx, shell, exe, base, timeout)
}

func loadWith(
	ctx context.Context, shell, exe string, base []string, limit time.Duration,
) ([]string, error) {
	result := run.Cmd(ctx, shell, loginShellArgs(), run.Opts{
		Dir:            "",
		Timeout:        limit,
		MaxOutputBytes: maxOutputBytes,
		Stdin:          "",
		Env:            append(slices.Clone(base), exeVariable+"="+exe),
	})
	if result.Overflowed != "" {
		return base, reason(shell, fmt.Errorf("%w (more than %d bytes)", ErrOutputTooLarge,
			maxOutputBytes))
	}

	fromShell, parseErr := parse([]byte(result.Stdout))
	if parseErr == nil {
		return merge(base, withoutExeVariable(fromShell)), nil
	}

	return base, reason(shell, why(result, limit, parseErr))
}

func why(result run.Result, limit time.Duration, parseErr error) error {
	switch {
	case result.Killed:
		return fmt.Errorf("%w after %s", ErrTimedOut, limit)
	case result.Signal != "":
		return fmt.Errorf("%w: stopped by %s", ErrShellFailed, result.Signal)
	case result.Code > 0:
		return fmt.Errorf("%w with exit code %d", ErrShellFailed, result.Code)
	case result.OutputLeftOpen:
		return parseErr
	case result.Spawn != "":
		return fmt.Errorf("%w: could not be started", ErrShellFailed)
	default:
		return parseErr
	}
}

func reason(shell string, err error) error {
	return fmt.Errorf("login shell %s: %w", shell, err)
}
