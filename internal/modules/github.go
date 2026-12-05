package modules

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
)

const (
	authTimeout  = 15 * time.Second
	maxAuthBytes = 256 << 10
)

var (
	// A GitHub login; an Enterprise Managed User's has an underscore.
	login       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$`)
	accountHead = regexp.MustCompile(
		`^(\x{2713}|\x{2714}|X|\x{2717}|x)[` + js.SpaceClass + `]+([^\n\r\x{2028}\x{2029}]*)$`)
	accountName = regexp.MustCompile(`(?:account|as) ([^` + js.SpaceClass + `]+)`)
	activeLine  = regexp.MustCompile(
		`(?i)^-?[` + js.SpaceClass + `]*Active account:[` + js.SpaceClass + `]*(true|false)`)
	factLine = regexp.MustCompile(`(?i)^-?[` + js.SpaceClass + `]*(?:` +
		`(?:Active account|Git operations protocol|Token(?: scopes)?):|` +
		`To re-authenticate|To (?:log in|authenticate))`)
	leadingDash = regexp.MustCompile(`^-[` + js.SpaceClass + `]*`)
	hostLine    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*\.[A-Za-z]{2,}$`)
	symbolsOnly = regexp.MustCompile(`^\W*$`)
	notSignedIn = regexp.MustCompile(`(?i)not logged in|not logged into`)
	// A token-shaped word never reaches the card, whatever gh printed around it.
	tokenWord = regexp.MustCompile(
		`\b(?:gh[opusr]_[A-Za-z0-9_]{8,}|github_pat_[A-Za-z0-9_]{8,})\b`)
)

// AuthRun is how one `gh auth status` ended.
type AuthRun struct {
	Exited     bool
	Code       int
	Out        string
	Err        string
	SpawnError string
}

// AuthRunner runs `gh auth status`.
type AuthRunner func(ctx context.Context) AuthRun

// GhAuthStatus runs the real `gh auth status`, with a time limit and a cap on its output.
func GhAuthStatus(ctx context.Context) AuthRun {
	result := run.Cmd(ctx, "gh", []string{"auth", "status"}, run.Opts{
		Dir: "", Timeout: authTimeout, MaxOutputBytes: maxAuthBytes, Stdin: "", Env: nil,
	})

	ended := AuthRun{
		Exited: true, Code: result.Code, Out: result.Stdout, Err: result.Stderr, SpawnError: "",
	}
	if result.Code >= 0 {
		return ended
	}

	ended.Exited = false

	ended.SpawnError = result.Spawn
	if ended.SpawnError == "" {
		ended.SpawnError = "killed"
	}

	return ended
}

type active int

const (
	activeUnknown active = iota
	activeYes
	activeNo
)

type account struct {
	ok     bool
	login  string
	active active
	why    string
}

// gh prints "account NAME" with an "Active account" line, or in older versions "as NAME".
func accounts(text string) []account {
	found := []account{}

	for raw := range strings.SplitSeq(text, "\n") {
		line := js.Trim(raw)
		if line == "" {
			continue
		}

		head := accountHead.FindStringSubmatch(line)
		if head != nil {
			found = append(found, newAccount(head[1], head[2]))

			continue
		}

		if len(found) == 0 {
			continue
		}

		describe(&found[len(found)-1], line)
	}

	return found
}

func newAccount(mark, rest string) account {
	works := mark == "✓"
	if mark == "\u2714" {
		works = true
	}

	named := ""

	match := accountName.FindStringSubmatch(rest)
	if match != nil {
		if login.MatchString(match[1]) {
			named = match[1]
		}
	}

	why := rest
	if works {
		why = ""
	}

	return account{ok: works, login: named, active: activeUnknown, why: why}
}

func describe(current *account, line string) {
	if match := activeLine.FindStringSubmatch(line); match != nil {
		current.active = activeNo
		if strings.EqualFold(match[1], "true") {
			current.active = activeYes
		}

		return
	}

	if current.ok {
		return
	}

	if factLine.MatchString(line) {
		return
	}

	if !strings.HasPrefix(line, "-") {
		return
	}

	if strings.Contains(current.why, ":") {
		return
	}

	current.why += ": " + leadingDash.ReplaceAllLiteralString(line, "")
}

// LoginFrom is the signed-in login `gh auth status` reports, only when it is a valid login.
func LoginFrom(text string) string {
	for _, found := range accounts(text) {
		if !found.ok {
			continue
		}

		if found.login != "" {
			return found.login
		}
	}

	return ""
}

// GitHubProbe is `gh auth status`.
func GitHubProbe(runner AuthRunner) Probe {
	return func(ctx context.Context) (ProbeResult, error) {
		ended := runner(ctx)
		text := ended.Out + "\n" + ended.Err
		found := accounts(text)

		live, isLive := liveAccount(found)
		if signedIn(ended, isLive) {
			return ProbeResult{OK: true, Detail: signedInDetail(found, live, isLive, text)}, nil
		}

		return ProbeResult{OK: false, Detail: failedDetail(ended, found, text)}, nil
	}
}

func liveAccount(found []account) (account, bool) {
	for _, candidate := range found {
		if !candidate.ok {
			continue
		}

		if candidate.active == activeNo {
			continue
		}

		return candidate, true
	}

	return account{}, false
}

func signedIn(ended AuthRun, isLive bool) bool {
	if !ended.Exited {
		return false
	}

	if ended.Code == 0 {
		return true
	}

	return isLive
}

func signedInDetail(found []account, live account, isLive bool, text string) string {
	name := ""
	if isLive {
		name = live.login
	}

	if name == "" {
		name = LoginFrom(text)
	}

	detail := "Signed in to GitHub"
	if name != "" {
		detail = "Signed in as " + name
	}

	for _, candidate := range found {
		if !candidate.ok {
			return detail + " (another account needs gh auth login)"
		}
	}

	return detail
}

func failedDetail(ended AuthRun, found []account, text string) string {
	if ended.SpawnError == "ENOENT" {
		return "The gh CLI was not found: install it, then run gh auth login"
	}

	if !ended.Exited {
		return "gh did not answer in time"
	}

	if notSignedIn.MatchString(text) {
		return "Not signed in: run gh auth login"
	}

	line := failingAccount(found).why
	if line == "" {
		line = firstMeaningfulLine(text)
	}

	detail := CleanDetail(tokenWord.ReplaceAllLiteralString(line, "***"), maxDetail)
	if detail == "" {
		return "gh auth status exited with " + strconv.Itoa(ended.Code)
	}

	return detail
}

func failingAccount(found []account) account {
	for _, candidate := range found {
		if candidate.ok {
			continue
		}

		if candidate.active == activeYes {
			return candidate
		}
	}

	for _, candidate := range found {
		if !candidate.ok {
			return candidate
		}
	}

	return account{}
}

func firstMeaningfulLine(text string) string {
	for raw := range strings.SplitSeq(text, "\n") {
		line := js.Trim(raw)
		if line == "" {
			continue
		}

		if symbolsOnly.MatchString(line) {
			continue
		}

		if hostLine.MatchString(line) {
			continue
		}

		return line
	}

	return ""
}
