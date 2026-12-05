package myprs

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/claytoncasey01/conn/internal/claude"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/nodepath"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	maxPartUnits    = 60
	hashShown       = 8
	worktreeCommand = "worktree"
)

var (
	errNameTooLong   = errors.New("the repo name is too long")
	errOwnerTooLong  = errors.New("the repo owner is too long")
	errNotARound     = errors.New("not a round")
	errNotSelfName   = errors.New("not a self-review name")
	errUnsafeRef     = errors.New("not a safe branch name")
	errNotWorktree   = errors.New("not a worktree path")
	errNotThisRound  = errors.New("the name is not this PR round's")
	errNoRepoPath    = errors.New("no repo path")
	errNoDataFolder  = errors.New("no data folder")
	controlCharacter = regexp.MustCompile(`[\x00-\x1f]`)
	shaShape         = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	promptField      = regexp.MustCompile(`\{(repo|pr|round|worktree|headRef|branch)\}`)
)

// SelfDisallowed is what a self-review session can never do, whatever its settings allow.
func SelfDisallowed() []string {
	return append(claude.SlackWrite(),
		"Bash(gh pr comment:*)",
		"Bash(gh pr review:*)",
		"Bash(gh pr merge:*)",
		"Bash(git push --force:*)",
		"Bash(git push -f:*)",
		"Bash(git push --force-with-lease:*)",
	)
}

// Self is how self-review sessions are named and what they start with.
type Self struct {
	Pattern *regexp.Regexp
	Prompt  string
}

func repoName(repo string) (string, error) {
	if !repos.IsName(repo) {
		return "", errNotRepoName
	}

	_, name, _ := strings.Cut(strings.ToLower(repo), "/")
	if js.Len(name) > maxPartUnits {
		return "", errNameTooLong
	}

	return name, nil
}

func ownerOf(repo string) (string, error) {
	if !repos.IsName(repo) {
		return "", errNotRepoName
	}

	owner, _, _ := strings.Cut(strings.ToLower(repo), "/")
	if js.Len(owner) > maxPartUnits {
		return "", errOwnerTooLong
	}

	return owner, nil
}

// Name is the session name of a self-review: self-<repo>-<n>, with -<round> after round 1.
func (s Self) Name(repo string, number, round float64) (string, error) {
	name, err := repoName(repo)
	if err != nil {
		return "", err
	}

	if !isCount(number) {
		return "", errNotNumber
	}

	if !isCount(round) {
		return "", errNotARound
	}

	out := "self-" + name + "-" + js.Number(number)
	if round > 1 {
		out += "-" + js.Number(round)
	}

	if !s.Pattern.MatchString(out) {
		return "", errNotSelfName
	}

	return out, nil
}

// Folder is a PR's worktree folder; the owner and hash keep a-b/c and a/b-c apart.
func Folder(dataDir, repo string, number float64) (string, error) {
	owner, err := ownerOf(repo)
	if err != nil {
		return "", err
	}

	name, err := repoName(repo)
	if err != nil {
		return "", err
	}

	if !isCount(number) {
		return "", errNotNumber
	}

	// SHA-1 here is a short, stable name for a repo, not a security measure.
	sum := sha1.Sum([]byte(owner + "/" + name))
	hash := hex.EncodeToString(sum[:])[:hashShown]

	return filepath.Join(dataDir, "myprs", owner+"-"+name+"-"+hash+"-"+js.Number(number)), nil
}

// PromptOpts are what a self-review prompt is filled in with.
type PromptOpts struct {
	Repo     string
	Number   float64
	Round    float64
	Worktree string
	HeadRef  string
}

// BuildPrompt fills the prompt's placeholders in one pass, so no value is read as one.
func (s Self) BuildPrompt(opts PromptOpts) (string, error) {
	_, err := repoName(opts.Repo)
	if err != nil {
		return "", err
	}

	if !isCount(opts.Number) {
		return "", errNotNumber
	}

	if !isCount(opts.Round) {
		return "", errNotARound
	}

	if !reviews.IsSafeRef(opts.HeadRef) {
		return "", errUnsafeRef
	}

	if opts.Worktree == "" {
		return "", errNotWorktree
	}

	if controlCharacter.MatchString(opts.Worktree) {
		return "", errNotWorktree
	}

	values := map[string]string{
		"repo": opts.Repo, "pr": js.Number(opts.Number), "round": js.Number(opts.Round),
		"worktree": opts.Worktree, "headRef": opts.HeadRef,
		"branch": "conn-self-" + js.Number(opts.Number),
	}

	return promptField.ReplaceAllStringFunc(s.Prompt, func(found string) string {
		return values[strings.Trim(found, "{}")]
	}), nil
}

// LaunchOpts are what one self-review launch opens.
type LaunchOpts struct {
	Repo     string
	Number   float64
	HeadRef  string
	Model    string
	Advisor  string
	Name     string
	RepoPath string
	DataDir  string
	Round    float64
}

// LaunchResult is how a launch went: the worktree and commit, or the command to paste.
type LaunchResult struct {
	OK            bool
	Worktree      string
	HeadSha       string
	Error         string
	ManualCommand string
	Note          string
}

func launchFailed(why string) LaunchResult {
	return LaunchResult{
		OK: false, Worktree: "", HeadSha: "", Error: why, ManualCommand: "", Note: "",
	}
}

type launchPlan struct {
	prompt, worktree string
	args             []string
}

// Launch opens a self-review, refusing a bad input before any call.
func (s Self) Launch(ctx context.Context, deps reviews.LaunchDeps, opts LaunchOpts) LaunchResult {
	plan, err := s.checks(opts)
	if err != nil {
		return launchFailed(err.Error())
	}

	worktree := plan.worktree
	steps := launchSteps{
		deps: deps, opts: opts, worktree: worktree,
		branch: "conn-self-" + js.Number(opts.Number), remote: "origin/" + opts.HeadRef,
		again: "press Self-review again",
	}

	if opts.Round > 1 {
		steps.again = "press Re-review again"
	}

	folder := deps.Exists(worktree)
	if folder {
		if !deps.Exists(filepath.Join(worktree, ".git")) {
			return launchFailed(worktree + " exists but is not a git worktree; remove it and " +
				steps.again)
		}
	}

	headSha, refusal, err := steps.checkOut(ctx, folder)
	if err != nil {
		return launchFailed(reviews.FirstLine(err))
	}

	if refusal != "" {
		return launchFailed(refusal)
	}

	return steps.open(ctx, plan, headSha)
}

func (s Self) checks(opts LaunchOpts) (launchPlan, error) {
	clone := nodepath.Base(opts.RepoPath)

	for _, bad := range []bool{
		// HEAD would make the fetch write through origin/HEAD, and a refs/ name is no branch.
		!reviews.IsSafeRef(opts.HeadRef), opts.HeadRef == "HEAD",
		strings.HasPrefix(opts.HeadRef, "refs/"),
	} {
		if bad {
			return launchPlan{}, errUnsafeRef
		}
	}

	name, err := s.Name(opts.Repo, opts.Number, opts.Round)
	if err != nil {
		return launchPlan{}, err
	}

	if opts.Name != name {
		return launchPlan{}, errNotThisRound
	}

	args, err := reviews.ClaudeArgs(opts.Name, opts.Model, opts.Advisor, s.Pattern,
		SelfDisallowed())
	if err != nil {
		return launchPlan{}, fmt.Errorf("%w", err)
	}

	return s.place(opts, clone, args)
}

func (s Self) place(opts LaunchOpts, clone string, args []string) (launchPlan, error) {
	switch clone {
	case "", ".", "..":
		return launchPlan{}, errNoRepoPath
	}

	if opts.DataDir == "" {
		return launchPlan{}, errNoDataFolder
	}

	folder, err := Folder(opts.DataDir, opts.Repo, opts.Number)
	if err != nil {
		return launchPlan{}, err
	}

	worktree := filepath.Join(folder, clone)

	prompt, err := s.BuildPrompt(PromptOpts{
		Repo: opts.Repo, Number: opts.Number, Round: opts.Round, Worktree: worktree,
		HeadRef: opts.HeadRef,
	})
	if err != nil {
		return launchPlan{}, err
	}

	return launchPlan{prompt: prompt, args: args, worktree: worktree}, nil
}

type launchSteps struct {
	deps                            reviews.LaunchDeps
	opts                            LaunchOpts
	worktree, branch, remote, again string
}

func (l launchSteps) git(ctx context.Context, args ...string) (string, error) {
	out, err := l.deps.Git(ctx, args, "")
	if err != nil {
		return "", fmt.Errorf("%w", err)
	}

	return js.Trim(out), nil
}

func (l launchSteps) checkOut(ctx context.Context, folder bool) (string, string, error) {
	// With a destination, so origin/<headRef> moves even where the refspec does not map it.
	_, err := l.git(ctx, "-C", l.opts.RepoPath, "fetch", "origin",
		"+refs/heads/"+l.opts.HeadRef+":refs/remotes/"+l.remote)
	if err != nil {
		return "", "", err
	}

	var refusal string

	behind := folder

	if folder {
		refusal, err = l.reuse(ctx)
	} else {
		behind, refusal, err = l.add(ctx)
	}

	if err != nil {
		return "", "", err
	}

	if refusal != "" {
		return "", refusal, nil
	}

	return l.settle(ctx, folder, behind)
}

func (l launchSteps) reuse(ctx context.Context) (string, error) {
	common, err := l.git(ctx, "-C", l.worktree, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}

	// A worktree of another clone is never reused: its origin is not this repo's.
	if !l.sameClone(common) {
		return l.worktree + " is not a worktree of the clone at " + l.opts.RepoPath +
			"; remove the folder and " + l.again, nil
	}

	status, err := l.git(ctx, "-C", l.worktree, "status", "--porcelain")
	if err != nil {
		return "", err
	}

	if status != "" {
		return l.worktree + " has uncommitted changes; commit or discard them and " + l.again,
			nil
	}

	current, err := l.git(ctx, "-C", l.worktree, "branch", "--show-current")
	if err != nil {
		return "", err
	}

	if current != l.branch {
		shown := current
		if shown == "" {
			shown = "a detached HEAD"
		}

		return l.worktree + " is on " + shown + ", not " + l.branch + "; check out " +
			l.branch + " there or remove the folder and " + l.again, nil
	}

	return "", nil
}

func (l launchSteps) sameClone(common string) bool {
	if common == "" {
		return false
	}

	return realOrAsIs(nodepath.Resolve(l.worktree, common)) ==
		realOrAsIs(nodepath.Resolve(l.opts.RepoPath, ".git"))
}

func realOrAsIs(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}

	absolute, err := filepath.Abs(resolved)
	if err != nil {
		return path
	}

	return absolute
}

func (l launchSteps) add(ctx context.Context) (bool, string, error) {
	repoPath := l.opts.RepoPath

	// Git refuses to add a worktree at the path of one whose folder was deleted by hand.
	_, err := l.git(ctx, "-C", repoPath, worktreeCommand, "prune")
	if err != nil {
		return false, "", err
	}

	listed, err := l.git(ctx, "-C", repoPath, "branch", "--list", l.branch)
	if err != nil {
		return false, "", err
	}

	if listed == "" {
		_, err = l.git(ctx, "-C", repoPath, worktreeCommand, "add", "-b", l.branch, l.worktree,
			l.remote)

		return false, "", err
	}

	ahead, err := l.git(ctx, "-C", repoPath, "rev-list", "--count", l.remote+".."+l.branch)
	if err != nil {
		return false, "", err
	}

	if ahead != "0" {
		return false, "the branch " + l.branch + " has work that is not on " + l.remote +
			": delete it (or push it, only if it belongs on the PR), then " + l.again, nil
	}

	_, err = l.git(ctx, "-C", repoPath, worktreeCommand, "add", l.worktree, l.branch)

	return true, "", err
}

func (l launchSteps) settle(ctx context.Context, folder, behind bool) (string, string, error) {
	if behind {
		_, err := l.git(ctx, "-C", l.worktree, "merge", "--ff-only", l.remote)
		if err != nil {
			return "", "", err
		}
	}

	headSha, err := l.git(ctx, "-C", l.worktree, "rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}

	if !folder {
		return headSha, "", nil
	}

	remoteSha, err := l.git(ctx, "-C", l.worktree, "rev-parse", l.remote)
	if err != nil {
		return "", "", err
	}

	if headSha != remoteSha {
		return "", "remove the worktree and branch " + l.branch + " (or push only if it " +
			"belongs on the PR), then " + l.again + ": " + l.worktree + " has work not on " +
			l.remote, nil
	}

	return headSha, "", nil
}

func (l launchSteps) open(ctx context.Context, plan launchPlan, headSha string) LaunchResult {
	if !shaShape.MatchString(headSha) {
		return launchFailed("could not read the commit " + l.worktree + " is at")
	}

	err := l.deps.Write(filepath.Join(l.worktree, ConnFolder, "prompt.md"), plan.prompt, false)
	if err == nil {
		// A replies file already there is not this round's, and a link to it would end the round.
		err = l.deps.Unlink(filepath.Join(l.worktree, ConnFolder), RepliesFile)
	}

	if err != nil {
		return launchFailed(reviews.FirstLine(&FailureError{Message: settings.NodeError(err)}))
	}

	reviews.ExcludeConn(ctx, l.deps, l.worktree)

	opened := l.deps.Open(ctx, reviews.ReviewSpec(l.deps.Claude, plan.args, l.worktree,
		l.opts.Name))
	if !opened.OK {
		return LaunchResult{
			OK: false, Worktree: l.worktree, HeadSha: headSha, Error: opened.Error,
			ManualCommand: opened.ManualCommand, Note: "",
		}
	}

	return LaunchResult{
		OK: true, Worktree: l.worktree, HeadSha: headSha, Error: "", ManualCommand: "",
		Note: opened.Note,
	}
}
