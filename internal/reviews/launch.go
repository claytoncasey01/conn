package reviews

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/claude"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/repos"
)

const (
	maxName              = 120
	hashShown            = 12
	lineUnits            = 400
	sharedFileMode       = 0o600
	folderMode           = 0o777
	gitWorktree          = "worktree"
	claudeFixedArguments = 9
	readPrompt           = "Read .conn/prompt.md and follow it exactly."
)

var (
	errNotLaunchCount = errors.New("not a launch count")
	errNotReviewName  = errors.New("not a review name")
	errNotModel       = errors.New("not a review model")
	errNotAdvisor     = errors.New("not an advisor choice")
	errNotToolRule    = errors.New("not a tool rule")
	errNotSha         = errors.New("not a commit sha")

	launchHead  = regexp.MustCompile(`^pr-(\d+)(?:\.(\d+))?-`)
	shaShape    = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
	safeRef     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
	control     = regexp.MustCompile(`[\x00-\x1f]`)
	promptField = regexp.MustCompile(`\{(pr|repo)\}`)
	remoteShape = regexp.MustCompile(`^(?:` + anyCase("git@github.com:") + `|` +
		anyCase("ssh://git@github.com/") + `|` + anyCase("https://github.com/") +
		`)([^/]+/[^/]+?)(?:` + anyCase(".git") + `)?/?$`)
	connExcluded = regexp.MustCompile(`(?m)^\.conn/?$`)
)

func anyCase(literal string) string {
	var out strings.Builder

	for _, char := range literal {
		upper := strings.ToUpper(string(char))
		lower := strings.ToLower(string(char))

		if upper == lower {
			out.WriteString(regexp.QuoteMeta(string(char)))

			continue
		}

		out.WriteString("[" + lower + upper + "]")
	}

	return out.String()
}

func splitRepo(repo string) (string, string, error) {
	if !repos.IsName(repo) {
		return "", "", errNotRepo
	}

	owner, name, _ := strings.Cut(strings.ToLower(repo), "/")

	return owner, name, nil
}

// Names is how review sessions are named: the pattern a name must match.
type Names struct {
	Pattern *regexp.Regexp
}

// ReviewName is the session name of a review, and of its worktree folder.
func (n Names) ReviewName(repo string, number int64, previous int) (string, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return "", err
	}

	if !safeNumber(number) {
		return "", errNotNumber
	}

	if previous < 0 {
		return "", errNotLaunchCount
	}

	head := "pr-" + strconv.FormatInt(number, 10)
	if previous > 0 {
		head += "." + strconv.Itoa(previous+1)
	}

	full := head + "-" + owner + "--" + name
	if hashedName(owner, full) {
		sum := sha1.Sum([]byte(owner + "/" + name))
		full = head + "-x" + hex.EncodeToString(sum[:])[:hashShown]
	}

	if !n.Pattern.MatchString(full) {
		return "", errNotReviewName
	}

	return full, nil
}

func hashedName(owner, plain string) bool {
	if strings.Contains(owner, "--") {
		return true
	}

	if strings.HasSuffix(owner, "-") {
		return true
	}

	return len(plain) > maxName
}

// IsReviewNameOf is whether name is the name of some launch of PR number of repo.
func (n Names) IsReviewNameOf(name, repo string, number int64) bool {
	match := launchHead.FindStringSubmatch(name)
	if match == nil {
		return false
	}

	if js.ToNumber(match[1]) != float64(number) {
		return false
	}

	nth := 1.0
	least := 1.0

	if match[2] != "" {
		nth = js.ToNumber(match[2])
		least = 2
	}

	if nth > maxSafeInteger {
		return false
	}

	if nth < least {
		return false
	}

	rebuilt, err := n.ReviewName(repo, number, int(nth)-1)
	if err != nil {
		return false
	}

	return rebuilt == name
}

// ReviewFolder is the folder of a PR's review worktrees: its first launch's name.
func (n Names) ReviewFolder(repo string, number int64) (string, error) {
	return n.ReviewName(repo, number, 0)
}

// ReviewWorktree is where a PR's review worktree is: `<dataDir>/reviews/<folder>/<repo name>`.
func (n Names) ReviewWorktree(dataDir, repo string, number int64) (string, error) {
	folder, err := n.ReviewFolder(repo, number)
	if err != nil {
		return "", err
	}

	_, name, _ := splitRepo(repo)

	return filepath.Join(dataDir, "reviews", folder, name), nil
}

// Prompts are the texts a review session starts with.
type Prompts struct {
	Review   string
	ReReview string
}

// BuildPrompt is what the review session starts with.
func (p Prompts) BuildPrompt(number int64, reReviewSha *string, repo string) (string, error) {
	if !safeNumber(number) {
		return "", errNotNumber
	}

	if !repos.IsName(repo) {
		return "", errNotRepo
	}

	values := map[string]string{"pr": strconv.FormatInt(number, 10), "repo": repo}
	first := promptField.ReplaceAllStringFunc(p.Review, func(field string) string {
		return values[strings.Trim(field, "{}")]
	})

	if reReviewSha == nil {
		return first, nil
	}

	if !shaShape.MatchString(*reReviewSha) {
		return "", errNotSha
	}

	return first + "\n" + strings.Replace(p.ReReview, "{sha}", *reReviewSha, 1), nil
}

// DraftFile is the file in a worktree's .conn folder that a review session writes to.
const DraftFile = "review.json"

// ReviewDisallowed is what a review session can never do, whatever its settings allow.
func ReviewDisallowed() []string {
	return append(claude.SlackWrite(),
		"Bash(gh pr create:*)",
		"Bash(gh issue create:*)",
		"Bash(git push:*)",
		"Bash(git * push)",
		"Bash(git * push *)",
		"Bash(gh pr review:*)",
		"Bash(gh pr comment:*)",
		"Bash(gh pr merge:*)",
		"Bash(gh pr edit:*)",
		"Bash(gh pr close:*)",
		"Bash(gh pr ready:*)",
		"Bash(gh pr reopen:*)",
		"Bash(gh issue comment:*)",
		"Bash(gh issue close:*)",
		"Bash(gh issue edit:*)",
		"Bash(*post_review.py*)",
		"Bash(gh api --method POST:*)",
		"Bash(gh api -X POST:*)",
		"Bash(gh api --method PATCH:*)",
		"Bash(gh api -X PATCH:*)",
		"Bash(gh api *-X*)",
		"Bash(gh api *--method*)",
		"Bash(gh api *-f *)",
		"Bash(gh api *-F *)",
		"Bash(gh api -f*)",
		"Bash(gh api -F*)",
		"Bash(gh api * -f*)",
		"Bash(gh api * -F*)",
		"Bash(gh api *--field*)",
		"Bash(gh api *--raw-field*)",
		"Bash(gh api *--input*)",
		"Bash(gh api graphql*)",
	)
}

// ClaudeArgs are the arguments claude starts a review session with.
func ClaudeArgs(name, model, advisorChoice string, pattern *regexp.Regexp, disallowed []string) (
	[]string, error,
) {
	if !pattern.MatchString(name) {
		return nil, errNotReviewName
	}

	if !isModel(model) {
		return nil, errNotModel
	}

	if !advisor.IsChoice(advisorChoice) {
		return nil, errNotAdvisor
	}

	args, err := ruleArgs(disallowed, claudeFixedArguments)
	if err != nil {
		return nil, err
	}

	args = append(args, "--name", name, "--model", model)
	args = append(args, advisor.ArgsNoSuggestions(advisorChoice)...)

	return append(args, "--", readPrompt), nil
}

func ruleArgs(disallowed []string, more int) ([]string, error) {
	args := make([]string, 0, len(disallowed)+more)

	if len(disallowed) > 0 {
		args = append(args, "--disallowedTools")
	}

	for _, rule := range disallowed {
		if rule == "" {
			return nil, errNotToolRule
		}

		if control.MatchString(rule) {
			return nil, errNotToolRule
		}

		args = append(args, rule)
	}

	return args, nil
}

// IsSafeRef is whether a branch name is safe as a git argument and in a path.
func IsSafeRef(ref string) bool {
	if !safeRef.MatchString(ref) {
		return false
	}

	return !strings.Contains(ref, "..")
}

// RemoteMatches is whether a git remote URL is GitHub's address of repo.
func RemoteMatches(url, repo string) bool {
	if repo == "" {
		return false
	}

	match := remoteShape.FindStringSubmatch(url)
	if match == nil {
		return false
	}

	return same(match[1], repo)
}

// WriteLaunchFile writes a file, making its folder first.
func WriteLaunchFile(path, content string, shared bool) error {
	err := os.MkdirAll(filepath.Dir(path), folderMode)
	if err != nil {
		return asIs(err)
	}

	if shared {
		return asIs(os.WriteFile(path, []byte(content), sharedFileMode))
	}

	err = CheckOwnFolder(filepath.Dir(path))
	if err != nil {
		return err
	}

	return writeNewPrivate(path, content)
}

// FirstLine is the first non-blank line of an error, trimmed and cut.
func FirstLine(err error) string {
	for line := range strings.SplitSeq(err.Error(), "\n") {
		trimmed := js.Trim(line)
		if trimmed != "" {
			return js.Slice(trimmed, lineUnits)
		}
	}

	return "git failed"
}

// LaunchDeps are the effects of launching a review.
type LaunchDeps struct {
	Git     func(ctx context.Context, args []string, dir string) (string, error)
	Open    launch.Opener
	Claude  string
	Write   func(path, content string, shared bool) error
	Unlink  func(folder, name string) error
	Exists  func(path string) bool
	Read    func(path string) (string, error)
	Origin  func(folder string) string
	Names   Names
	Prompts Prompts
}

// LaunchOpts are what one launch opens.
type LaunchOpts struct {
	Repo        string
	Number      int64
	BaseRef     string
	Model       string
	Advisor     string
	Name        string
	RepoPath    string
	DataDir     string
	ReReviewSha *string
}

// LaunchResult is how a launch went: the worktree, or why not.
type LaunchResult struct {
	OK            bool
	Worktree      string
	Error         string
	ManualCommand string
	Note          string
}

func launchFailed(why string) LaunchResult {
	return LaunchResult{OK: false, Worktree: "", Error: why, ManualCommand: "", Note: ""}
}

// ExcludeConn adds `.conn/` to the worktree's exclude file; best effort.
func ExcludeConn(ctx context.Context, deps LaunchDeps, worktree string) {
	out, err := deps.Git(ctx, []string{"rev-parse", "--git-path", "info/exclude"}, worktree)
	if err != nil {
		return
	}

	exclude := js.Trim(out)

	path := exclude
	if !strings.HasPrefix(exclude, "/") {
		path = filepath.Join(worktree, exclude)
	}

	current := ""

	if deps.Exists(path) {
		current, err = deps.Read(path)
		if err != nil {
			return
		}
	}

	if connExcluded.MatchString(jsLines(current)) {
		return
	}

	separator := ""

	if current != "" {
		if !strings.HasSuffix(current, "\n") {
			separator = "\n"
		}
	}

	_ = deps.Write(path, current+separator+".conn/\n", true)
}

func jsLines(content string) string {
	return strings.NewReplacer("\r", "\n", " ", "\n", " ", "\n").Replace(content)
}

// Open opens a review, refusing bad input before any call.
func Open(ctx context.Context, deps LaunchDeps, opts LaunchOpts) LaunchResult {
	prompt, args, err := launchChecks(deps, opts)
	if err != nil {
		return launchFailed(err.Error())
	}

	worktree, err := deps.Names.ReviewWorktree(opts.DataDir, opts.Repo, opts.Number)
	if err != nil {
		return launchFailed(err.Error())
	}

	folder := deps.Exists(worktree)
	if folder {
		if !deps.Exists(filepath.Join(worktree, ".git")) {
			return launchFailed(worktree +
				" exists but is not a git worktree; remove it and press REVIEW again")
		}

		if deps.Origin(worktree) != strings.ToLower(opts.Repo) {
			return launchFailed(worktree + " is not a worktree of " + opts.Repo +
				"; remove it and press REVIEW again")
		}
	}

	err = checkOut(ctx, deps, opts, worktree, folder)
	if err != nil {
		return launchFailed(FirstLine(err))
	}

	err = prepareConnFolder(deps, worktree, prompt)
	if err != nil {
		return launchFailed(FirstLine(nodeError(err)))
	}

	ExcludeConn(ctx, deps, worktree)

	opened := deps.Open(ctx, ReviewSpec(deps.Claude, args, worktree, opts.Name))
	if !opened.OK {
		kept := ""
		if opened.ManualCommand != "" {
			kept = worktree
		}

		return LaunchResult{
			OK: false, Worktree: kept, Error: opened.Error, ManualCommand: opened.ManualCommand,
			Note: "",
		}
	}

	return LaunchResult{
		OK: true, Worktree: worktree, Error: "", ManualCommand: "", Note: opened.Note,
	}
}

func prepareConnFolder(deps LaunchDeps, worktree, prompt string) error {
	err := removeStaleDraft(deps, worktree)
	if err != nil {
		return err
	}

	return deps.Write(filepath.Join(worktree, connFolder, "prompt.md"), prompt, false)
}

func removeStaleDraft(deps LaunchDeps, worktree string) error {
	err := deps.Unlink(filepath.Join(worktree, connFolder), DraftFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}

// ErrNotOwnFolder is a folder Conn's own files are not written into.
var ErrNotOwnFolder = errors.New("not a folder of your own; remove it, then try again")

var (
	errUnsafeRef = errors.New("not a safe branch name")
	errNotThisPR = errors.New("the name is not this PR's")
	errNoClone   = errors.New("no clone of the repo")
	errNoData    = errors.New("no data folder")
)

// ReviewSpec is what a review session runs: claude, its arguments, the worktree.
func ReviewSpec(claude string, args []string, worktree, name string) pty.Spec {
	return pty.Spec{
		Argv: append([]string{claude}, args...), Dir: worktree, Env: nil, Name: name,
	}
}

func launchChecks(deps LaunchDeps, opts LaunchOpts) (string, []string, error) {
	if !IsSafeRef(opts.BaseRef) {
		return "", nil, errUnsafeRef
	}

	prompt, err := deps.Prompts.BuildPrompt(opts.Number, opts.ReReviewSha, opts.Repo)
	if err != nil {
		return "", nil, err
	}

	args, err := ClaudeArgs(opts.Name, opts.Model, opts.Advisor, deps.Names.Pattern,
		ReviewDisallowed())
	if err != nil {
		return "", nil, err
	}

	if !deps.Names.IsReviewNameOf(opts.Name, opts.Repo, opts.Number) {
		return "", nil, errNotThisPR
	}

	if !absolutePath(opts.RepoPath) {
		return "", nil, errNoClone
	}

	if !strings.HasPrefix(opts.DataDir, "/") {
		return "", nil, errNoData
	}

	return prompt, args, nil
}

func absolutePath(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}

	return !strings.Contains(path, "\x00")
}

func checkOut(
	ctx context.Context, deps LaunchDeps, opts LaunchOpts, worktree string, folder bool,
) error {
	base := "origin/" + opts.BaseRef

	_, err := deps.Git(ctx, []string{"-C", opts.RepoPath, "fetch", "origin", opts.BaseRef}, "")
	if err != nil {
		return err
	}

	if folder {
		_, err = deps.Git(ctx, []string{"-C", worktree, "checkout", "--detach", base}, "")

		return err
	}

	_, err = deps.Git(ctx, []string{"-C", opts.RepoPath, gitWorktree, "prune"}, "")
	if err != nil {
		return err
	}

	_, err = deps.Git(ctx, []string{
		"-C", opts.RepoPath, gitWorktree, "add", "--detach", worktree, base,
	}, "")

	return err
}
