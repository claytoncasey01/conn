// Package origin finds the GitHub repo of a folder from its git config, with no git process.
package origin

import (
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	maxConfigBytes   = 1_000_000
	maxPointerBytes  = 4096
	maxFoldersUp     = 64
	maxCacheEntries  = 1000
	maxFolderEntries = 4096

	headRefPrefix = "refs/heads/"
)

const space = `[` + js.SpaceClass + `]`

const notEndOfLine = `[^\n\r\x{2028}\x{2029}]`

var (
	gitdirLine = regexp.MustCompile(`^gitdir:` + space + `*(` + notEndOfLine + `+?)` + space +
		`*$`)
	sectionLine = regexp.MustCompile(`^\[` + space + `*([A-Za-z0-9.-]+)(?:` + space +
		`+"((?:[^"\\]|\\` + notEndOfLine + `)*)")?` + space + `*\]`)
	urlLine   = regexp.MustCompile(`(?i)^url` + space + `*=` + space + `*(` + notEndOfLine + `*)$`)
	trackLine = regexp.MustCompile(`(?i)^(remote|merge)` + space + `*=` + space + `*(` +
		notEndOfLine + `*)$`)
	quoted    = regexp.MustCompile(`^"((?:[^"\\]|\\` + notEndOfLine + `)*)"`)
	comment   = regexp.MustCompile(`[#;]`)
	escaped   = regexp.MustCompile(`\\(` + notEndOfLine + `)`)
	lineBreak = regexp.MustCompile(`\r?\n`)
)

// How says which step found a clone.
type How string

// The steps, in the order they are tried.
const (
	HowSettings How = "settings"
	HowRoot     How = "root"
	HowProjects How = "projects"
)

// Clone is where a repo's local clone is and which step found it.
type Clone struct {
	Path string `json:"path"`
	How  How    `json:"how"`
}

type cached struct {
	modified time.Time
	repo     string
}

// Reader reads folders' repos, remembering each config file's answer until it changes.
type Reader struct {
	mu    sync.Mutex
	cache map[string]cached
}

// NewReader is a reader that remembers nothing yet.
func NewReader() *Reader {
	return &Reader{mu: sync.Mutex{}, cache: map[string]cached{}}
}

// Of is the lowercase owner/repo of a folder's GitHub origin, or "".
func (r *Reader) Of(folder string) string {
	config, found := folderConfig(folder)
	if !found {
		return ""
	}

	info, err := os.Stat(config)

	r.mu.Lock()
	defer r.mu.Unlock()

	if err != nil {
		delete(r.cache, config)

		return ""
	}

	if !info.Mode().IsRegular() {
		return ""
	}

	hit, isCached := r.cache[config]
	if isCached {
		if hit.modified.Equal(info.ModTime()) {
			return hit.repo
		}
	}

	repo := originRepo(config, info.Size())

	if len(r.cache) >= maxCacheEntries {
		clear(r.cache)
	}

	r.cache[config] = cached{modified: info.ModTime(), repo: repo}

	return repo
}

// FolderRepo is the repo of a folder that EXISTS, else "".
func (r *Reader) FolderRepo(folder string) string {
	if !isFolder(folder) {
		return ""
	}

	return r.Of(folder)
}

// CloneFor finds where the local clone of repo is: the settings entry, clone root, ~/projects.
func (r *Reader) CloneFor(repo string, current settings.Settings, home string) (Clone, bool) {
	if !repos.IsName(repo) {
		return Clone{Path: "", How: ""}, false
	}

	name := strings.ToLower(repo)

	for _, candidate := range candidates(repo, current, home) {
		if !isRepoRoot(candidate.Path) {
			continue
		}

		if r.Of(candidate.Path) == name {
			return candidate, true
		}
	}

	return Clone{Path: "", How: ""}, false
}

// ClonesIn are the repositories cloned directly in parents, as CloneFor would find them there.
func (r *Reader) ClonesIn(parents []string, maxFolders int) []string {
	found := []string{}
	left := maxFolders

	for _, parent := range parents {
		if left <= 0 {
			break
		}

		names := listNames(parent, left)
		left -= len(names)

		for _, name := range names {
			if repo := r.cloneIn(filepath.Join(parent, name)); repo != "" {
				found = append(found, repo)
			}
		}
	}

	return found
}

func listNames(folder string, maxCount int) []string {
	dir, err := os.Open(folder)
	if err != nil {
		return nil
	}

	defer func() { _ = dir.Close() }()

	names, err := dir.Readdirnames(maxCount)
	if err != nil {
		return nil
	}

	slices.Sort(names)

	return names
}

func (r *Reader) cloneIn(folder string) string {
	if !isRepoRoot(folder) {
		return ""
	}

	repo := r.Of(folder)
	_, name, _ := strings.Cut(repo, "/")

	if name != strings.ToLower(filepath.Base(folder)) {
		return ""
	}

	return repo
}

func candidates(repo string, current settings.Settings, home string) []Clone {
	_, segment, _ := strings.Cut(repo, "/")

	var tries []Clone

	configured := current.Repos.Clones.Get(strings.ToLower(repo))
	if configured != "" {
		tries = append(tries, Clone{Path: configured, How: HowSettings})
	}

	if current.Repos.CloneRoot != nil {
		for _, path := range namedLike(*current.Repos.CloneRoot, segment) {
			tries = append(tries, Clone{Path: path, How: HowRoot})
		}
	}

	for _, path := range namedLike(filepath.Join(home, "projects"), segment) {
		tries = append(tries, Clone{Path: path, How: HowProjects})
	}

	return tries
}

// Visible reports whether something in repo may be shown, kept or fetched under allow.
func Visible(repo string, allow []string) bool {
	if repo == "" {
		return true
	}

	return repos.Allowed(repo, allow)
}

// UpstreamOf is the branch on origin that a local branch tracks, as git config names it.
func UpstreamOf(folder, branch string) string {
	if branch == "" {
		return ""
	}

	config, found := folderConfig(folder)
	if !found {
		return ""
	}

	text, readable := readConfig(config)
	if !readable {
		return ""
	}

	tracking := branchTracking(text, branch)
	if tracking.remote != "origin" {
		return ""
	}

	name, isHead := strings.CutPrefix(tracking.merge, headRefPrefix)
	if !isHead {
		return ""
	}

	parsed, _ := settings.ParseBranch(name)

	return parsed
}

type tracking struct {
	remote string
	merge  string
}

// Git reads the last value of a key.
func branchTracking(text, branch string) tracking {
	var found tracking

	inBranch := false

	for _, line := range lineBreak.Split(text, -1) {
		trimmed := js.Trim(line)
		if skipped(trimmed) {
			continue
		}

		if trimmed[0] == '[' {
			inBranch = parseHeader(trimmed).isBranch(branch)

			continue
		}

		if !inBranch {
			continue
		}

		match := trackLine.FindStringSubmatch(trimmed)
		if match == nil {
			continue
		}

		if strings.EqualFold(match[1], "remote") {
			found.remote = value(match[2])

			continue
		}

		found.merge = value(match[2])
	}

	return found
}

func folderConfig(folder string) (string, bool) {
	if !filepath.IsAbs(folder) {
		return "", false
	}

	if strings.ContainsRune(folder, 0) {
		return "", false
	}

	return configPath(filepath.Clean(folder))
}

type step int

const (
	stepUp step = iota
	stepFound
	stepFailed
)

func configPath(folder string) (string, bool) {
	current := folder

	for range maxFoldersUp {
		config, outcome := configAt(current)

		switch outcome {
		case stepFound:
			return config, true
		case stepFailed:
			return "", false
		case stepUp:
		}

		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}

		current = parent
	}

	return "", false
}

// A link is never followed, so a link to another clone's .git cannot lend its repository.
func configAt(folder string) (string, step) {
	dotGit := filepath.Join(folder, ".git")

	info, err := os.Lstat(dotGit)
	if err != nil {
		return "", stepUp
	}

	if info.IsDir() {
		return filepath.Join(dotGit, "config"), stepFound
	}

	if !info.Mode().IsRegular() {
		return "", stepUp
	}

	return worktreeConfig(folder, dotGit)
}

func worktreeConfig(folder, dotGit string) (string, step) {
	line, _ := firstLine(dotGit)

	match := gitdirLine.FindStringSubmatch(line)
	if match == nil {
		return "", stepFailed
	}

	gitDir := resolve(folder, match[1])

	common, readable := firstLine(filepath.Join(gitDir, "commondir"))
	if !readable {
		return filepath.Join(gitDir, "config"), stepFound
	}

	common = js.Trim(common)
	if common == "" {
		return filepath.Join(gitDir, "config"), stepFound
	}

	return filepath.Join(resolve(gitDir, common), "config"), stepFound
}

func firstLine(path string) (string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}

	defer func() { _ = file.Close() }()

	buffer := make([]byte, maxPointerBytes+1)

	size, err := io.ReadFull(file, buffer)
	if !wholeRead(err) {
		return "", false
	}

	if size > maxPointerBytes {
		return "", false
	}

	text := strings.ToValidUTF8(string(buffer[:size]), "\ufffd")

	return beforeFirst(text, lineBreak), true
}

func wholeRead(err error) bool {
	if err == nil {
		return true
	}

	if errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}

	return errors.Is(err, io.EOF)
}

func resolve(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}

	return filepath.Join(base, path)
}

func originRepo(config string, size int64) string {
	if size > maxConfigBytes {
		return ""
	}

	text, err := os.ReadFile(config)
	if err != nil {
		return ""
	}

	url := originURL(strings.ToValidUTF8(string(text), "\ufffd"))
	if url == "" {
		return ""
	}

	return repos.FromRemote(url)
}

func readConfig(config string) (string, bool) {
	info, err := os.Stat(config)
	if err != nil {
		return "", false
	}

	if info.Size() > maxConfigBytes {
		return "", false
	}

	text, err := os.ReadFile(config)
	if err != nil {
		return "", false
	}

	return strings.ToValidUTF8(string(text), "\ufffd"), true
}

func originURL(text string) string {
	inOrigin := false

	for _, line := range lineBreak.Split(text, -1) {
		trimmed := js.Trim(line)
		if skipped(trimmed) {
			continue
		}

		if trimmed[0] == '[' {
			inOrigin = parseHeader(trimmed).isRemote("origin")

			continue
		}

		if !inOrigin {
			continue
		}

		match := urlLine.FindStringSubmatch(trimmed)
		if match != nil {
			return value(match[1])
		}
	}

	return ""
}

func skipped(trimmed string) bool {
	if trimmed == "" {
		return true
	}

	switch trimmed[0] {
	case '#', ';':
		return true
	}

	return false
}

type sectionHeader struct {
	word   string
	sub    string
	hasSub bool
}

func parseHeader(line string) sectionHeader {
	match := sectionLine.FindStringSubmatchIndex(line)
	if match == nil {
		return sectionHeader{word: "", sub: "", hasSub: false}
	}

	header := sectionHeader{word: line[match[2]:match[3]], sub: "", hasSub: false}
	if match[4] >= 0 {
		header.sub = line[match[4]:match[5]]
		header.hasSub = true
	}

	return header
}

func (h sectionHeader) isRemote(name string) bool {
	if !h.hasSub {
		return false
	}

	if !strings.EqualFold(h.word, "remote") {
		return false
	}

	return h.sub == name
}

func (h sectionHeader) isBranch(name string) bool {
	if !h.hasSub {
		return false
	}

	if !strings.EqualFold(h.word, "branch") {
		return false
	}

	return escaped.ReplaceAllString(h.sub, "$1") == name
}

func value(raw string) string {
	match := quoted.FindStringSubmatch(js.Trim(raw))
	if match != nil {
		return match[1]
	}

	return js.Trim(beforeFirst(raw, comment))
}

func beforeFirst(text string, pattern *regexp.Regexp) string {
	location := pattern.FindStringIndex(text)
	if location == nil {
		return text
	}

	return text[:location[0]]
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}

	return info.IsDir()
}

func isRepoRoot(path string) bool {
	if !isFolder(path) {
		return false
	}

	info, err := os.Stat(filepath.Join(path, ".git"))
	if err != nil {
		return false
	}

	if info.IsDir() {
		return true
	}

	return info.Mode().IsRegular()
}

func namedLike(parent, name string) []string {
	return namedLikeWithin(parent, name, maxFolderEntries)
}

func namedLikeWithin(parent, name string, maxEntries int) []string {
	lower := strings.ToLower(name)

	var found []string

	for _, entry := range listNames(parent, maxEntries) {
		if strings.ToLower(entry) == lower {
			found = append(found, entry)
		}
	}

	const (
		rankAsked = iota
		rankLower
		rankOther
	)

	rank := func(entry string) int {
		switch entry {
		case name:
			return rankAsked
		case lower:
			return rankLower
		}

		return rankOther
	}

	slices.SortStableFunc(found, func(first, second string) int {
		return cmp.Compare(rank(first), rank(second))
	})

	paths := make([]string, 0, len(found))
	for _, entry := range found {
		paths = append(paths, filepath.Join(parent, entry))
	}

	return paths
}
