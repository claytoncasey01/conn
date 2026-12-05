// Package update holds the rules for telling whether a newer Conn release exists.
package update

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// ReleasesURL is where Conn's releases are published.
	ReleasesURL = "https://github.com/claytoncasey01/conn/releases"

	// Command installs the latest release.
	Command = "curl -fsSL " + ReleasesURL + "/latest/download/install.sh | sh"

	startDelay = 10 * time.Second

	checkEvery = 24 * time.Hour
)

const maxVersionDigits = 9

const versionParts = 3

// Kind is what a check found.
type Kind int

const (
	// Unchecked means no check was made: this build has no release version, such as a dev build.
	Unchecked Kind = iota
	// UpToDate means the latest release is not newer than this build.
	UpToDate
	// Available means a newer release exists.
	Available
	// Failed means the check could not tell, and Result.Err says why.
	Failed
	// Publishing means a newer release exists but its app is not attached to it yet.
	Publishing
)

// Result is the outcome of one check.
type Result struct {
	Kind   Kind
	Latest string
	Err    error
}

type version struct {
	numbers    [versionParts]int
	preRelease string
}

var errNotVersion = errors.New("not a release version like v1.2.3")

var errTagTooLong = errors.New("release tag is too long")

var versionPattern = regexp.MustCompile(fmt.Sprintf(
	`^v(\d{1,%[1]d})\.(\d{1,%[1]d})\.(\d{1,%[1]d})(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`,
	maxVersionDigits,
))

func parse(tag string) (version, error) {
	var parsed version

	match := versionPattern.FindStringSubmatch(tag)
	if match == nil {
		return parsed, fmt.Errorf("%q: %w", tag, errNotVersion)
	}

	for index := range parsed.numbers {
		number, err := strconv.Atoi(match[index+1])
		if err != nil {
			return parsed, fmt.Errorf("reading a number of %q: %w", tag, err)
		}

		parsed.numbers[index] = number
	}

	parsed.preRelease = match[versionParts+1]

	return parsed, nil
}

// newer reports whether latest is newer than current; pre-releases are compared by presence only.
func newer(current, latest string) bool {
	currentVersion, err := parse(current)
	if err != nil {
		return false
	}

	latestVersion, err := parse(latest)
	if err != nil {
		return false
	}

	for index := range currentVersion.numbers {
		if latestVersion.numbers[index] > currentVersion.numbers[index] {
			return true
		}

		if latestVersion.numbers[index] < currentVersion.numbers[index] {
			return false
		}
	}

	if currentVersion.preRelease == "" {
		return false
	}

	return latestVersion.preRelease == ""
}

func evaluate(current, latest string, fetchErr error) Result {
	_, err := parse(current)
	if err != nil {
		return Result{Kind: Unchecked, Latest: "", Err: nil}
	}

	if fetchErr != nil {
		return Result{Kind: Failed, Latest: "", Err: fetchErr}
	}

	if len(latest) > maxTagBytes {
		wrapped := fmt.Errorf("reading the latest release: %w", errTagTooLong)

		return Result{Kind: Failed, Latest: "", Err: wrapped}
	}

	_, err = parse(latest)
	if err != nil {
		wrapped := fmt.Errorf("reading the latest release: %w", err)

		return Result{Kind: Failed, Latest: "", Err: wrapped}
	}

	if newer(current, latest) {
		return Result{Kind: Available, Latest: latest, Err: nil}
	}

	return Result{Kind: UpToDate, Latest: latest, Err: nil}
}

func withApp(available Result, attached bool, appErr error) Result {
	if available.Kind != Available {
		panic("update.withApp: the result is not Available")
	}

	if appErr != nil {
		wrapped := fmt.Errorf("asking whether %s has its app: %w", available.Latest, appErr)

		return Result{Kind: Failed, Latest: "", Err: wrapped}
	}

	if !attached {
		return Result{Kind: Publishing, Latest: available.Latest, Err: nil}
	}

	return available
}

// Enabled reports whether the update check is on, given the value of CONN_UPDATE_CHECK.
func Enabled(raw string) bool {
	return !slices.Contains(offValues(), strings.ToLower(strings.TrimSpace(raw)))
}

func offValues() []string { return []string{"off", "false", "0", "no", "none", "disabled"} }
