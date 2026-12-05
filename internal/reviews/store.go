package reviews

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
)

const fileVersion = 2

// Limits on what the file keeps.
const (
	keepMs      = 14 * 86_400_000
	foundKeepMs = 86_400_000
	// MaxFound is the most discoveries kept waiting.
	MaxFound       = 300
	maxSafeInteger = 1<<53 - 1
)

// The launch models.
const (
	ModelSonnet = "sonnet"
	ModelOpus   = "opus"
)

var (
	slackTS     = regexp.MustCompile(`^\d{9,11}\.\d{1,9}$`)
	channelName = regexp.MustCompile(`^#[a-z0-9._-]{1,80}$`)
	numberKey   = regexp.MustCompile(`^[1-9]\d{0,15}$`)
	keyShape    = regexp.MustCompile(`^([^#` + js.SpaceClass + `]+)#([1-9]\d{0,15})$`)

	errNotRepo   = errors.New("not a repo name")
	errNotNumber = errors.New("not a PR number")
)

// SlackPost is the first post about a PR in a chosen channel.
type SlackPost struct {
	TS        string  `json:"ts"`
	Permalink string  `json:"permalink"`
	PostedAt  float64 `json:"postedAt"`
	Channel   *string `json:"channel"`
}

// DMPost is the first Slack DM that asked for a review of a PR (1:1, from a person).
type DMPost struct {
	TS        string  `json:"ts"`
	Permalink string  `json:"permalink"`
	PostedAt  float64 `json:"postedAt"`
}

// Launch is one REVIEW press.
type Launch struct {
	At             float64      `json:"at"`
	Model          string       `json:"model"`
	Name           string       `json:"name"`
	HeadSha        string       `json:"headSha"`
	Worktree       string       `json:"worktree"`
	SessionID      *string      `json:"sessionId"`
	ClosedAt       *float64     `json:"closedAt"`
	Clone          string       `json:"clone,omitempty"`
	Draft          *StoredDraft `json:"draft,omitempty"`
	DraftProblem   []string     `json:"draftProblem,omitempty"`
	DraftProblemAt float64      `json:"draftProblemAt,omitempty"`
}

// Why a stored draft is no longer the review to post.
const (
	// SetAsideReviewed is a review of mine that landed on GitHub after the draft was written.
	SetAsideReviewed = "reviewed"
	// SetAsideNewer is a newer launch of the PR: its review replaces this one.
	SetAsideNewer = "newer"
)

// StoredDraft is a draft as a launch keeps it.
type StoredDraft struct {
	Draft

	Inline        []bool   `json:"inline"`
	DiffTries     int      `json:"diffTries,omitempty"`
	FileAt        float64  `json:"fileAt"`
	PostedAt      *float64 `json:"postedAt"`
	URL           *string  `json:"url"`
	PostedVerdict *Verdict `json:"postedVerdict"`
	SetAside      *string  `json:"setAside"`
}

func liveDraft(launch *Launch) bool {
	if launch.Draft == nil {
		return false
	}

	return launch.Draft.SetAside == nil
}

// Scan is the back-off bookkeeping of one scan of one PR.
type Scan struct {
	Tries  float64 `json:"tries"`
	LastAt float64 `json:"lastAt"`
}

// ThreadScan is the thread scan's bookkeeping, with the head it was started for.
type ThreadScan struct {
	Tries   float64 `json:"tries"`
	LastAt  float64 `json:"lastAt"`
	HeadSha string  `json:"headSha"`
}

// Ended is how a PR stopped being open: merged, closed or gone.
type Ended struct {
	How string  `json:"how"`
	At  float64 `json:"at"`
}

// Entry is what the file keeps per PR.
type Entry struct {
	Slack       *SlackPost `json:"slack"`
	SlackAskAt  *float64   `json:"slackAskAt"`
	DM          *DMPost    `json:"dm"`
	DMLastAt    *float64   `json:"dmLastAt"`
	FirstSeenAt float64    `json:"firstSeenAt"`
	Launches    []*Launch  `json:"launches"`
	Scan        Scan       `json:"scan"`
	ThreadScan  ThreadScan `json:"threadScan"`
	Requested   bool       `json:"requested"`
	Ended       *Ended     `json:"ended"`
	SeenAt      float64    `json:"seenAt"`
	PlacedAt    *float64   `json:"placedAt,omitempty"`
}

// FoundSlack is a post a scan found.
type FoundSlack struct {
	TS        string `json:"ts"`
	Permalink string `json:"permalink"`
	Channel   string `json:"channel"`
}

// FoundDM is the DMs a scan found about one PR.
type FoundDM struct {
	FirstTS   string `json:"firstTs"`
	Permalink string `json:"permalink"`
	LastTS    string `json:"lastTs"`
}

// Found is a PR a scan named that is not known yet.
type Found struct {
	At    float64     `json:"at"`
	Slack *FoundSlack `json:"slack"`
	DM    *FoundDM    `json:"dm"`
}

// File is reviews.json.
type File struct {
	Version    int             `json:"version"`
	Cursors    *js.Map[string] `json:"cursors"`
	DMCursorTS *string         `json:"dmCursorTs"`
	PRs        *js.Map[*Entry] `json:"prs"`
	Found      *js.Map[*Found] `json:"found"`
	Legacy     *js.Map[*Entry] `json:"legacy"`
}

// EmptyFile is a file with nothing in it.
func EmptyFile() *File {
	return &File{
		Version: fileVersion, Cursors: js.NewMap[string](), DMCursorTS: nil,
		PRs: js.NewMap[*Entry](), Found: js.NewMap[*Found](), Legacy: js.NewMap[*Entry](),
	}
}

// PRKey is the key of a PR: `owner/repo#n`, lowercase.
func PRKey(repo string, number int64) (string, error) {
	if !repos.IsName(repo) {
		return "", errNotRepo
	}

	if !safeNumber(number) {
		return "", errNotNumber
	}

	return keyOf(repo, number), nil
}

// KeyParts is a key's repo and number.
type KeyParts struct {
	Repo   string `json:"repo"`
	Number int64  `json:"number"`
}

// ParseKey is a key's repo and number, and false when it is not a key.
func ParseKey(key string) (KeyParts, bool) {
	match := keyShape.FindStringSubmatch(key)
	if match == nil {
		return KeyParts{Repo: "", Number: 0}, false
	}

	if !repos.IsName(match[1]) {
		return KeyParts{Repo: "", Number: 0}, false
	}

	if match[1] != strings.ToLower(match[1]) {
		return KeyParts{Repo: "", Number: 0}, false
	}

	number, ok := digitsNumber(match[2])
	if !ok {
		return KeyParts{Repo: "", Number: 0}, false
	}

	return KeyParts{Repo: match[1], Number: number}, true
}

func digitsNumber(text string) (int64, bool) {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, false
	}

	if value > maxSafeInteger {
		return 0, false
	}

	return int64(value), true
}

func safeNumber(number int64) bool {
	if number <= 0 {
		return false
	}

	return number <= maxSafeInteger
}

func object(value any) *js.Object {
	found, _ := value.(*js.Object)

	return found
}

func member(value *js.Object, key string) (any, bool) {
	return value.Get(key)
}

func memberOf(value *js.Object, key string) any {
	found, _ := value.Get(key)

	return found
}

func number(value any) (float64, bool) {
	found, isNumber := value.(float64)
	if !isNumber {
		return 0, false
	}

	if math.IsNaN(found) {
		return 0, false
	}

	if math.IsInf(found, 0) {
		return 0, false
	}

	return found, true
}

func numberOrNull(value any, present bool) (*float64, bool) {
	if !present {
		return nil, false
	}

	if value == nil {
		return nil, true
	}

	found, ok := number(value)
	if !ok {
		return nil, false
	}

	return &found, true
}

func text(value any) (string, bool) {
	found, isText := value.(string)

	return found, isText
}

func asLaunch(value any) *Launch {
	raw := object(value)
	if raw == nil {
		return nil
	}

	when, atOK := number(memberOf(raw, "at"))
	model, _ := text(memberOf(raw, "model"))
	name, nameOK := text(memberOf(raw, "name"))
	headSha, headOK := text(memberOf(raw, "headSha"))
	worktree, worktreeOK := text(memberOf(raw, "worktree"))

	if !all(atOK, isModel(model), nameOK, headOK, worktreeOK) {
		return nil
	}

	sessionID, sessionOK := sessionOf(raw)
	closedValue, closedPresent := member(raw, "closedAt")
	closedAt, closedOK := numberOrNull(closedValue, closedPresent)

	if !sessionOK {
		return nil
	}

	if !closedOK {
		return nil
	}

	clone, _ := text(memberOf(raw, "clone"))
	if !strings.HasPrefix(clone, "/") {
		clone = ""
	}

	if strings.Contains(clone, "\x00") {
		clone = ""
	}

	problemAt, _ := number(memberOf(raw, "draftProblemAt"))

	return &Launch{
		At: when, Model: model, Name: name, HeadSha: headSha, Worktree: worktree,
		SessionID: sessionID, ClosedAt: closedAt, Clone: clone,
		Draft: asStoredDraft(memberOf(raw, "draft")), DraftProblem: asProblems(raw),
		DraftProblemAt: problemAt,
	}
}

func sessionOf(raw *js.Object) (*string, bool) {
	value, present := member(raw, "sessionId")
	if !present {
		return nil, false
	}

	if value == nil {
		return nil, true
	}

	found, isText := text(value)
	if !isText {
		return nil, false
	}

	return &found, true
}

func isModel(model string) bool {
	if model == ModelSonnet {
		return true
	}

	return model == ModelOpus
}

func all(checks ...bool) bool {
	for _, check := range checks {
		if !check {
			return false
		}
	}

	return true
}

func asScan(value any) (Scan, bool) {
	raw := object(value)
	if raw == nil {
		return Scan{Tries: 0, LastAt: 0}, false
	}

	tries, triesOK := number(memberOf(raw, "tries"))
	lastAt, lastOK := number(memberOf(raw, "lastAt"))

	if !all(triesOK, lastOK) {
		return Scan{Tries: 0, LastAt: 0}, false
	}

	return Scan{Tries: tries, LastAt: lastAt}, true
}

func asEnded(value any) *Ended {
	raw := object(value)
	if raw == nil {
		return nil
	}

	when, atOK := number(memberOf(raw, "at"))
	if !atOK {
		return nil
	}

	how, _ := text(memberOf(raw, "how"))

	switch how {
	case EndedMerged, EndedClosed, endedGone:
		return &Ended{How: how, At: when}
	}

	return nil
}

func asSlack(value any, present bool) (*SlackPost, bool) {
	if !present {
		return nil, false
	}

	if value == nil {
		return nil, true
	}

	raw := object(value)
	if raw == nil {
		return nil, false
	}

	stamp, tsOK := text(memberOf(raw, "ts"))
	permalink, linkOK := text(memberOf(raw, "permalink"))
	postedAt, postedOK := number(memberOf(raw, "postedAt"))

	if !all(tsOK, linkOK, postedOK) {
		return nil, false
	}

	var channel *string

	name, _ := text(memberOf(raw, "channel"))
	if channelName.MatchString(name) {
		channel = &name
	}

	return &SlackPost{TS: stamp, Permalink: permalink, PostedAt: postedAt, Channel: channel}, true
}

func asDM(value any) (*DMPost, bool) {
	if value == nil {
		return nil, true
	}

	raw := object(value)
	if raw == nil {
		return nil, false
	}

	stamp, tsOK := text(memberOf(raw, "ts"))
	permalink, linkOK := text(memberOf(raw, "permalink"))
	postedAt, postedOK := number(memberOf(raw, "postedAt"))

	if !all(tsOK, linkOK, postedOK) {
		return nil, false
	}

	return &DMPost{TS: stamp, Permalink: permalink, PostedAt: postedAt}, true
}
