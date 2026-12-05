package openwork

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/nodepath"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	maxSlugWords    = 6
	maxSlugUnits    = 48
	worktreeTimeout = 15 * time.Second
	worktreePrefix  = "worktree "
	gitDirLines     = 2
	argRevParse     = "rev-parse"
	argPorcelain    = "--porcelain"
	argWorktree     = "worktree"
	maxBuildRepos   = 200
)

var (
	originHead = regexp.MustCompile(`(?m)^ref:[` + js.SpaceClass + `]*refs/remotes/origin/(.+?)[` +
		js.SpaceClass + `]*$`)
	pullURL = regexp.MustCompile(
		`^https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/pull/[0-9]+$`)
	notSlug    = regexp.MustCompile(`[^a-z0-9]+`)
	edgeDashes = regexp.MustCompile(`^-+|-+$`)
	endDashes  = regexp.MustCompile(`-+$`)
)

// Sh runs a command without a shell, stopped after timeout.
type Sh func(ctx context.Context, name string, args []string, dir string,
	timeout time.Duration) (string, error)

// ShInput is Sh with input written to the command's standard input.
type ShInput func(ctx context.Context, name string, args []string, dir, input string,
	timeout time.Duration) (string, error)

// Target is one repository a run may build in.
type Target struct {
	Repo   string
	Clone  string
	Base   string
	Reason string
}

// CloneFinder is the local clone of a repository per the settings, false when there is none.
type CloneFinder func(repo string, current settings.Settings) (string, bool)

// BuildTargets are the repositories a run may build in.
func BuildTargets(current settings.Settings, seen []string, find CloneFinder,
	defaultOf func(clone string) (string, bool),
) []Target {
	names := AllowedRepos(current, seen)
	targets := make([]Target, 0, len(names))

	for _, repo := range names {
		targets = append(targets, targetFor(repo, current, find, defaultOf))
	}

	return targets
}

// AllowedRepos are the allowed repositories Settings names, at most maxBuildRepos.
func AllowedRepos(current settings.Settings, seen []string) []string {
	jira := current.Atlassian.Jira

	named := []string{}
	if jira.BuildRepo != nil {
		named = append(named, *jira.BuildRepo)
	}

	named = slices.Concat(named, current.Repos.Allow, current.Repos.Clones.Keys(), seen,
		slices.Sorted(maps.Keys(jira.BaseBranches)))

	type ranked struct {
		name    string
		pattern int
	}

	listed := []ranked{}
	once := map[string]bool{}

	for _, name := range named {
		pattern, allowed := patternOf(name, current.Repos.Allow)
		if !allowed {
			continue
		}

		if once[js.Lower(name)] {
			continue
		}

		once[js.Lower(name)] = true
		listed = append(listed, ranked{name: name, pattern: pattern})
	}

	slices.SortStableFunc(listed, func(left, right ranked) int {
		return left.pattern - right.pattern
	})

	listed = listed[:min(len(listed), maxBuildRepos)]

	names := make([]string, 0, len(listed))
	for _, entry := range listed {
		names = append(names, entry.name)
	}

	return names
}

func patternOf(name string, allow []string) (int, bool) {
	if !repos.IsName(name) {
		return 0, false
	}

	for index, pattern := range allow {
		if repos.Allowed(name, []string{pattern}) {
			return index, true
		}
	}

	return 0, false
}

func targetFor(repo string, current settings.Settings, find CloneFinder,
	defaultOf func(clone string) (string, bool),
) Target {
	if !repos.Allowed(repo, current.Repos.Allow) {
		return Target{Repo: repo, Clone: "", Base: "", Reason: notAllowed(repo)}
	}

	clone, found := find(repo, current)
	if !found {
		return Target{
			Repo: repo, Clone: "", Base: "",
			Reason: "No local clone of " + repo + ": set a folder in Settings.",
		}
	}

	if base := current.Atlassian.Jira.BaseFor(repo); base != nil {
		return Target{Repo: repo, Clone: clone, Base: *base, Reason: ""}
	}

	base, known := defaultOf(clone)
	if !known {
		return Target{Repo: repo, Clone: clone, Base: "", Reason: "conn could not tell the " +
			"default branch of " + nodepath.Base(clone) + ": set a Base branch on the Atlassian " +
			"card in Settings."}
	}

	return Target{Repo: repo, Clone: clone, Base: base, Reason: ""}
}

func notAllowed(repo string) string {
	return repo + " is not an allowed repository: add it in Settings."
}

// ChooseTargets are the targets a START chose, and every problem with the choice.
func ChooseTargets(all []Target, chosen []string, fallback *string) ([]Target, []string) {
	names := chosen
	if len(names) == 0 {
		if fallback == nil {
			return []Target{}, []string{"Choose at least one repository."}
		}

		names = []string{*fallback}
	}

	picked := []Target{}
	problems := []string{}

	if len(names) > maxLegs {
		problems = append(problems, "Choose at most "+strconv.Itoa(maxLegs)+
			" repositories, not "+strconv.Itoa(len(names))+".")
		names = names[:maxLegs]
	}

	choice := choosing{names: map[string]bool{}, clones: map[string]string{}}

	for _, name := range names {
		found, problem := choice.choose(all, name)
		if problem != "" {
			problems = append(problems, problem)

			continue
		}

		picked = append(picked, found)
	}

	return picked, problems
}

type choosing struct {
	names  map[string]bool
	clones map[string]string
}

func (c choosing) choose(all []Target, name string) (Target, string) {
	if name == "" {
		return Target{}, "An empty repository name was chosen."
	}

	if c.names[js.Lower(name)] {
		return Target{}, name + " is chosen twice."
	}

	c.names[js.Lower(name)] = true

	index := slices.IndexFunc(all, func(each Target) bool {
		return js.Lower(each.Repo) == js.Lower(name)
	})
	if index < 0 {
		return Target{}, notAllowed(name)
	}

	found := all[index]
	if found.Clone == "" {
		return Target{}, reasonOr(found.Reason)
	}

	folder := filepath.Clean(found.Clone)
	if earlier, taken := c.clones[folder]; taken {
		return Target{}, found.Repo + " is the same clone as " + earlier + ": " + folder + "."
	}

	c.clones[folder] = found.Repo

	if found.Reason != "" {
		return Target{}, found.Reason
	}

	return found, ""
}

// DefaultBranch is the default branch of a clone, read from its git config on disk.
func DefaultBranch(clone string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(clone, ".git", "refs", "remotes", "origin", "HEAD"))
	if err != nil {
		return "", false
	}

	match := originHead.FindStringSubmatch(jsLines(js.DecodeUTF8(data, false)))
	if match == nil {
		return "", false
	}

	return settings.ParseBranch(match[1])
}

func jsLines(content string) string {
	return strings.NewReplacer("\r", "\n", " ", "\n", " ", "\n").Replace(content)
}

// PRURLRepo is the owner/repo of a GitHub pull request URL, "" for anything else.
func PRURLRepo(url string) string {
	match := pullURL.FindStringSubmatch(url)
	if match == nil {
		return ""
	}

	if !repos.IsName(match[1]) {
		return ""
	}

	return match[1]
}

// Slug is the title's part of a branch name.
func Slug(title string) string {
	slug := notSlug.ReplaceAllString(js.Lower(title), "-")
	slug = edgeDashes.ReplaceAllString(slug, "")

	words := strings.Split(slug, "-")
	slug = strings.Join(words[:min(len(words), maxSlugWords)], "-")
	slug = slug[:min(len(slug), maxSlugUnits)]

	return endDashes.ReplaceAllString(slug, "")
}

func ticketNumber(key string) float64 {
	return js.ToNumber(key[strings.LastIndex(key, "-")+1:])
}

func realPath(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return nodepath.Resolve("", resolved)
	}

	return nodepath.Resolve("", path)
}

// LinkedWorktreeRepo is the folder of the repository path is a linked worktree of.
func LinkedWorktreeRepo(ctx context.Context, path string, run Sh) (string, bool) {
	out, err := run(ctx, "git", []string{argRevParse, "--git-dir", "--git-common-dir"}, path,
		worktreeTimeout)
	if err != nil {
		return "", false
	}

	lines := strings.Split(js.Trim(out), "\n")
	if len(lines) < gitDirLines {
		return "", false
	}

	gitDir := nodepath.Resolve(path, lines[0])
	common := nodepath.Resolve(path, lines[1])

	if gitDir == common {
		return "", false
	}

	if nodepath.Base(common) != ".git" {
		return "", false
	}

	main := nodepath.Dir(common)

	listed, err := run(ctx, "git", []string{argWorktree, "list", argPorcelain}, main,
		worktreeTimeout)
	if err != nil {
		return "", false
	}

	// git lists real paths; a folder reached through a link (macOS /var) is the same one.
	for line := range strings.SplitSeq(listed, "\n") {
		listedPath, found := strings.CutPrefix(line, worktreePrefix)
		if !found {
			continue
		}

		if realPath(listedPath) == realPath(path) {
			return main, true
		}
	}

	return "", false
}

func joinPath(parts ...string) string { return filepath.Join(parts...) }

func dirOf(path string) string { return nodepath.Dir(path) }

func baseOf(path string) string { return nodepath.Base(path) }
