// Package config holds Conn's fixed values and tuning.
package config

import (
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
)

// Summary models by name.
const (
	Haiku  = "claude-haiku-5-5"
	Sonnet = "claude-sonnet-5-5"
)

const dataFolderName = "conn"

const (
	defaultCloseMinutes = 10
	minCloseMinutes     = 1
	maxCloseMinutes     = 60
)

const (
	defaultGreptileBot = "greptile-apps"

	defaultThemeIndex = "claytoncasey01/conn-themes"
)

const (
	summaryCostUSDMax         = 1.0
	summaryTimeout            = 60 * time.Second
	reviewPoll                = 180 * time.Second
	reviewFirstWindowDays     = 2
	reviewScanCostUSDMax      = 0.5
	reviewScanTimeout         = 90 * time.Second
	reviewDMScanInterval      = 600 * time.Second
	reviewChannelScanInterval = 600 * time.Second
)

var (
	themeRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	dots      = regexp.MustCompile(`^\.+$`)
)

// LookupFunc reads one environment variable and whether it is set.
type LookupFunc func(key string) (string, bool)

// Config is what the server runs with.
type Config struct {
	Home                      string
	ClaudeDir                 string
	DataDir                   string
	DefaultDataDir            string
	ClaudeBin                 string
	CmuxBin                   string
	RexBin                    string
	ThemesUser                string
	ThemeIndex                string
	TranscriptsRoot           string
	SummaryModel              string
	SummaryCostUSDMax         float64
	SummaryTimeout            time.Duration
	ReviewPrompt              string
	ReReviewLine              string
	ReviewPoll                time.Duration
	ReviewFirstWindowDays     int
	ReviewScanModel           string
	ReviewScanCostUSDMax      float64
	ReviewScanTimeout         time.Duration
	ReviewDMScanInterval      time.Duration
	ReviewChannelScanInterval time.Duration
	ReviewCloseAfter          time.Duration
	MaxReviewCloseAfter       time.Duration
	ReviewNamePattern         *regexp.Regexp
	FindingBots               []string
	ProtectedHeads            []string
	GreptileTrigger           string
	GreptileBot               string
	SelfNamePattern           *regexp.Regexp
	SelfReviewPrompt          string
	ReviewMe                  string
	Dry                       Dry
	DrySeed                   string
	DataEnv                   string
}

// Dry says which modules run dry.
type Dry struct {
	MyPrs   bool
	Reviews bool
	Work    bool
}

// Any is whether any module runs dry.
func (d Dry) Any() bool {
	if d.MyPrs {
		return true
	}

	if d.Reviews {
		return true
	}

	return d.Work
}

// DefaultDataDir is the default CONN_DATA: $XDG_CONFIG_HOME/conn, else ~/.config/conn.
func DefaultDataDir(lookup LookupFunc) string {
	base := valueOf(lookup, "XDG_CONFIG_HOME")
	if filepath.IsAbs(base) {
		return filepath.Join(base, dataFolderName)
	}

	return filepath.Join(valueOf(lookup, "HOME"), ".config", dataFolderName)
}

// FromEnv builds the configuration from lookup.
func FromEnv(lookup LookupFunc) Config {
	home := valueOf(lookup, "HOME")
	claudeDir := filepath.Join(home, ".claude")
	transcripts := filepath.Join(claudeDir, "projects")
	defaultData := DefaultDataDir(lookup)
	data := valueOr(lookup, "CONN_DATA", defaultData)
	closeMinutes := parseCloseMinutes(valueOf(lookup, "CONN_REVIEW_CLOSE_MIN"))

	return Config{
		Home:                      home,
		ClaudeDir:                 claudeDir,
		DataDir:                   data,
		DefaultDataDir:            defaultData,
		ClaudeBin:                 valueOr(lookup, "CONN_CLAUDE", "claude"),
		CmuxBin:                   valueOr(lookup, "CONN_CMUX", "cmux"),
		RexBin:                    valueOr(lookup, "CONN_REX", "rex"),
		ThemesUser:                filepath.Join(data, "themes"),
		ThemeIndex:                parseThemeIndex(valueOf(lookup, "CONN_THEME_INDEX")),
		TranscriptsRoot:           valueOr(lookup, "CONN_TRANSCRIPTS", transcripts),
		SummaryModel:              valueOr(lookup, "CONN_SUMMARY_MODEL", Haiku),
		SummaryCostUSDMax:         summaryCostUSDMax,
		SummaryTimeout:            summaryTimeout,
		ReviewPrompt:              reviewPrompt,
		ReReviewLine:              reReviewLine,
		ReviewPoll:                reviewPoll,
		ReviewFirstWindowDays:     reviewFirstWindowDays,
		ReviewScanModel:           Haiku,
		ReviewScanCostUSDMax:      reviewScanCostUSDMax,
		ReviewScanTimeout:         reviewScanTimeout,
		ReviewDMScanInterval:      reviewDMScanInterval,
		ReviewChannelScanInterval: reviewChannelScanInterval,
		ReviewCloseAfter:          time.Duration(closeMinutes) * time.Minute,
		MaxReviewCloseAfter:       maxCloseMinutes * time.Minute,
		ReviewNamePattern: regexp.MustCompile(
			`^pr-\d+(?:\.\d+)?(?:-[a-z0-9._-]{1,160})?$`),
		FindingBots:      parseBots(valueOf(lookup, "CONN_FINDING_BOTS")),
		ProtectedHeads:   parseHeads(valueOf(lookup, "CONN_PROTECTED_HEADS")),
		GreptileTrigger:  "@greptile review",
		GreptileBot:      parseGreptileBot(valueOf(lookup, "CONN_GREPTILE_BOT")),
		SelfNamePattern:  regexp.MustCompile(`^self-[a-z0-9._-]{1,60}-\d+(-\d+)?$`),
		SelfReviewPrompt: selfReviewPrompt,
		ReviewMe:         js.Trim(valueOf(lookup, "CONN_REVIEW_ME")),
		Dry: Dry{
			MyPrs:   valueOf(lookup, "CONN_MYPRS_DRY") == "1",
			Reviews: valueOf(lookup, "CONN_REVIEWS_DRY") == "1",
			Work:    valueOf(lookup, "CONN_WORK_DRY") == "1",
		},
		DrySeed: valueOf(lookup, "CONN_DRY_SEED"),
		DataEnv: valueOf(lookup, "CONN_DATA"),
	}
}

func valueOf(lookup LookupFunc, key string) string {
	value, _ := lookup(key)

	return value
}

func valueOr(lookup LookupFunc, key, fallback string) string {
	value, ok := lookup(key)
	if !ok {
		return fallback
	}

	return value
}

func parseCloseMinutes(raw string) int {
	if js.Trim(raw) == "" {
		return defaultCloseMinutes
	}

	minutes := js.ToNumber(raw)
	if math.IsNaN(minutes) {
		return defaultCloseMinutes
	}

	if math.IsInf(minutes, 0) {
		return defaultCloseMinutes
	}

	return int(min(maxCloseMinutes, max(minCloseMinutes, math.Floor(minutes))))
}

func split(list string) []string {
	var entries []string

	for entry := range strings.SplitSeq(list, ",") {
		entry = js.Trim(entry)
		if entry != "" {
			entries = append(entries, entry)
		}
	}

	return entries
}

func defaultFindingBots() []string { return []string{"greptile-apps", "devin-ai-integration"} }

func parseBots(list string) []string {
	bots := split(list)
	if len(bots) == 0 {
		return defaultFindingBots()
	}

	return bots
}

func parseGreptileBot(raw string) string {
	login := js.Trim(raw)
	if login == "" {
		return defaultGreptileBot
	}

	return login
}

func defaultProtectedHeads() []string {
	return []string{"main", "master", "develop", "staging", "release/*"}
}

func parseHeads(list string) []string {
	heads := split(list)
	if len(heads) == 0 {
		return defaultProtectedHeads()
	}

	return heads
}

// IsRepoName reports whether repo is a plain owner/repo, as it goes into a URL.
func IsRepoName(repo string) bool {
	if !themeRepo.MatchString(repo) {
		return false
	}

	return !slices.ContainsFunc(strings.Split(repo, "/"), dots.MatchString)
}

// ThemeIndexOff are the values that turn the gallery off.
func ThemeIndexOff() []string { return []string{"off", "false", "0", "none", "no", "disabled"} }

func parseThemeIndex(raw string) string {
	value := js.Trim(raw)
	if slices.Contains(ThemeIndexOff(), strings.ToLower(value)) {
		return ""
	}

	if IsRepoName(value) {
		return value
	}

	return defaultThemeIndex
}
