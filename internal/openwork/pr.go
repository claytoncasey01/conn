package openwork

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	pushTimeout   = 180 * time.Second
	createTimeout = 60 * time.Second
	gitTimeout    = 15 * time.Second
	removeTimeout = 60 * time.Second
	dryPRWait     = 1200 * time.Millisecond
	dryMoveWait   = 800 * time.Millisecond
	dryPRFirst    = 1700
	dryPRSpread   = 90
	dryPRLegStep  = 100
	prMerged      = "merged"
	prClosed      = "closed"
	githubOff     = "GitHub is off. Enable it in Settings."
	prBodyFile    = "pr-body.md"
	// maxPRBodyBytes bounds the PR body; GitHub takes 65,536 characters.
	maxPRBodyBytes = 64 << 10
)

var (
	statusName = regexp.MustCompile(`^[A-Za-z][\w .&()/-]{0,39}$`)
	pullNumber = regexp.MustCompile(`/pull/([0-9]+)`)
)

func wellKnown() []string {
	return []string{"main", "master", "develop", "development", "staging", "hotfix"}
}

func (w *Work) isProtected(leg *Leg) bool {
	names := append(wellKnown(), leg.Base, leg.PRBase)

	if configured := w.settings().Atlassian.Jira.BaseBranch; configured != nil {
		if *configured != "" {
			names = append(names, *configured)
		}
	}

	if own := w.settings().Atlassian.Jira.BaseFor(leg.Repo); own != nil {
		if *own != "" {
			names = append(names, *own)
		}
	}

	if leg.Clone != "" {
		if branch, known := DefaultBranch(leg.Clone); known {
			names = append(names, branch)
		}
	}

	return slices.Contains(names, leg.Branch)
}

func plainBranch(name string) bool {
	_, valid := settings.ParseBranch(name)

	return valid
}

func (w *Work) pushRefusal(key string, leg *Leg) (Reply, bool) {
	refusal := badRequest("refusing to push " + leg.Branch)

	for _, name := range []string{leg.Branch, leg.Base, leg.PRBase} {
		if !plainBranch(name) {
			return refusal, true
		}
	}

	if w.isProtected(leg) {
		return refusal, true
	}

	if !strings.HasPrefix(leg.Branch, strings.ToLower(key)+"-") {
		return refusal, true
	}

	if !w.moduleEnabled(settings.ModuleGitHub) {
		return conflict(githubOff), true
	}

	return Reply{}, false
}

func (w *Work) repoRefusal(leg *Leg, repo string) (Reply, bool) {
	if w.deps.Dry {
		return w.dryRepoRefusal(leg)
	}

	if repo == "" {
		return conflict("Could not tell which repository " + leg.Worktree + " belongs to."), true
	}

	if !w.allowed(repo) {
		return conflict(repo + " is not an allowed repository: add it in Settings."), true
	}

	return Reply{}, false
}

func (w *Work) dryRepoRefusal(leg *Leg) (Reply, bool) {
	if leg.Repo == "" {
		return Reply{}, false
	}

	if w.allowed(leg.Repo) {
		return Reply{}, false
	}

	return conflict(leg.Repo + " is not an allowed repository: add it in Settings."), true
}

func (w *Work) prRefusal(repo string) string {
	if !w.on() {
		return jira.Off
	}

	if !w.moduleEnabled(settings.ModuleGitHub) {
		return "GitHub is off. Enable it in Settings"
	}

	if !w.allowed(repo) {
		return repo + " is not an allowed repository: add it in Settings"
	}

	return ""
}

// prBody is text, never a path handed to gh: a repository can commit a link to a secret.
func (w *Work) prBody(step *task, leg *Leg) (string, error) {
	bodyFile := filepath.Join(leg.Worktree, connFolder, prBodyFile)

	body, found, err := readPRBody(bodyFile)
	if err != nil {
		return "", err
	}

	if found {
		return body, nil
	}

	var subjects string

	step.outside(func() {
		subjects, err = w.sh("git", []string{
			"log", "origin/" + leg.Base + "..HEAD",
			"--format=- %s",
		}, leg.Worktree, 0)
	})

	if err != nil {
		return "", err
	}

	body = fallbackBody(subjects)

	err = reviews.WriteLaunchFile(bodyFile, body, false)
	if err != nil {
		return "", nodeError{err: err}
	}

	return body, nil
}

func readPRBody(path string) (string, bool, error) {
	file, err := reviews.OpenInOwnFolder(filepath.Dir(path), filepath.Base(path))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}

	if errors.Is(err, reviews.ErrNotOwnFolder) {
		return "", false, nodeError{err: err}
	}

	if err != nil {
		return "", false, textError(path + " is not a file the PR body can be read from (a " +
			"link is never followed): remove it, then press OPEN PR again")
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return "", false, nodeError{err: err}
	}

	if !info.Mode().IsRegular() {
		return "", false, textError(path + " is not a regular file: remove it, then press " +
			"OPEN PR again")
	}

	data, err := io.ReadAll(io.LimitReader(file, maxPRBodyBytes+1))
	if err != nil {
		return "", false, nodeError{err: err}
	}

	err = checkPRBody(path, data)
	if err != nil {
		return "", false, err
	}

	return string(data), true, nil
}

func checkPRBody(path string, data []byte) error {
	reasons := []string{}

	if len(data) > maxPRBodyBytes {
		reasons = append(reasons, fmt.Sprintf("is larger than %d bytes, more than a pull "+
			"request body holds", maxPRBodyBytes))
	}

	if bytes.IndexByte(data, 0) >= 0 {
		reasons = append(reasons, "holds a NUL byte")
	}

	if !utf8.Valid(data) {
		reasons = append(reasons, "is not UTF-8 text")
	}

	if len(reasons) == 0 {
		return nil
	}

	return textError(path + " " + strings.Join(reasons, ", ") + ": fix it, then press OPEN " +
		"PR again")
}

const fallbackBodyEnd = "\n\n## How it was verified\n\n" +
	"Not recorded: the session did not write .conn/pr-body.md.\n"

const fallbackBodyStart = "## What changed and why\n\n"

func fallbackBody(subjects string) string {
	clean := strings.ReplaceAll(strings.ToValidUTF8(subjects, "\uFFFD"), "\x00", "")
	room := maxPRBodyBytes - len(fallbackBodyStart) - len(fallbackBodyEnd)

	return fallbackBodyStart + cutAtCharacter(clean, room) + fallbackBodyEnd
}

func cutAtCharacter(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}

	end := maxBytes
	for range utf8.UTFMax {
		if utf8.RuneStart(text[end]) {
			break
		}

		end--
	}

	return text[:end]
}

func (w *Work) commitsAhead(step *task, leg *Leg) (float64, error) {
	var (
		count float64
		err   error
	)

	step.outside(func() { count, err = w.countAhead(leg) })

	return count, err
}

func (w *Work) countAhead(leg *Leg) (float64, error) {
	out, err := w.sh("git", []string{"rev-list", "--count", "origin/" + leg.Base + "..HEAD"},
		leg.Worktree, gitTimeout)
	if err != nil {
		return 0, err
	}

	count := js.ToNumber(js.Trim(out))
	if math.IsNaN(count) {
		return 0, nil
	}

	return count, nil
}

func (w *Work) prRepoAllowed(leg *Leg, repo string) bool {
	if repo == "" {
		return false
	}

	if !w.allowed(repo) {
		return false
	}

	if leg.Repo != "" {
		return w.allowed(leg.Repo)
	}

	return true
}

func finished(state string) bool {
	switch state {
	case prMerged, prClosed:
		return true
	}

	return false
}

func countLines(text string) int {
	count := 0

	for line := range strings.SplitSeq(text, "\n") {
		if line != "" {
			count++
		}
	}

	return count
}

func legKey(key, repo string) string { return key + " " + js.Lower(repo) }

func (w *Work) legBusy(key string, leg *Leg) bool { return w.busyPR[legKey(key, leg.Repo)] }

func (w *Work) runBusy(record *Record) bool {
	return slices.ContainsFunc(record.Repos, func(leg *Leg) bool {
		return w.legBusy(record.Key, leg)
	})
}

func (w *Work) hold(key string, legs []*Leg) func() {
	for _, leg := range legs {
		w.busyPR[legKey(key, leg.Repo)] = true
	}

	return func() {
		for _, leg := range legs {
			delete(w.busyPR, legKey(key, leg.Repo))
		}
	}
}

func legSaid(record *Record, leg *Leg, message string) string {
	if len(record.Repos) == 1 {
		return message
	}

	if strings.Contains(message, leg.Repo) {
		return message
	}

	return leg.Repo + ": " + message
}

func errorText(reply Reply) string {
	message, _ := reply.Body.Get("error")
	text, _ := message.(string)

	return text
}

type legRefusal struct {
	leg          *Leg
	reply        Reply
	needsNothing bool
}

type legCheck func(leg *Leg) (reply Reply, refused, needsNothing bool)

func siftLegs(legs []*Leg, check legCheck) ([]*Leg, []legRefusal) {
	kept := make([]*Leg, 0, len(legs))
	refused := []legRefusal{}

	for _, leg := range legs {
		reply, isRefused, needsNothing := check(leg)
		if isRefused {
			refused = append(refused, legRefusal{
				leg: leg, reply: reply, needsNothing: needsNothing,
			})

			continue
		}

		kept = append(kept, leg)
	}

	return kept, refused
}

func refusedAll(record *Record, refused []legRefusal) Reply {
	if len(refused) == 0 {
		return conflict("every leg already has a pull request")
	}

	first := refused[0]
	if len(refused) == 1 {
		if len(record.Repos) == 1 {
			return first.reply
		}

		return bad(first.reply.Code, legSaid(record, first.leg, errorText(first.reply)))
	}

	messages := make([]string, 0, len(refused))
	for _, each := range refused {
		messages = append(messages, legSaid(record, each.leg, errorText(each.reply)))
	}

	return bad(first.reply.Code, strings.Join(messages, "; "))
}

func (w *Work) logRefused(record *Record, refused []legRefusal) {
	for _, each := range refused {
		if each.needsNothing {
			continue
		}

		w.log(record, logError, legSaid(record, each.leg, errorText(each.reply)))
	}
}

func legsAsked(record *Record, repo string) ([]*Leg, Reply, bool) {
	if repo == "" {
		return record.Repos, Reply{}, false
	}

	leg, found := record.legFor(repo)
	if !found {
		return nil, notFound(record.Key + " does not build in " + repo), true
	}

	return []*Leg{leg}, Reply{}, false
}

func (w *Work) workerOf(record *Record, leg *Leg) *Leg {
	if record.Layout == layoutSplit {
		return leg
	}

	return record.lead()
}
