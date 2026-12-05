package openwork

import (
	"strings"

	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/prstatus"
)

func Research(work *Work, key string) error {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)
	record.State = stateStarting

	return work.research(work.held(), record)
}

func PollPR(work *Work, key string) error {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)

	return work.pollPR(work.held(), record, record.lead())
}

func DryStatus(work *Work, key string) prstatus.Status {
	work.mu.Lock()
	defer work.mu.Unlock()

	return work.dryStatus(&Record{Key: key}, &Leg{})
}

func FixDry(work *Work, key string) {
	work.mu.Lock()
	defer work.mu.Unlock()

	work.dryFixed[legKey(key, "")] = true
	work.dryPolls[legKey(key, "")] = 0
}

func TouchAll(work *Work) {
	work.mu.Lock()
	defer work.mu.Unlock()

	for _, key := range work.runs.Keys() {
		record, _ := work.runs.Get(key)
		work.touch(record)
	}
}

func Snapshot(work *Work) []byte {
	work.mu.Lock()
	defer work.mu.Unlock()

	records := work.snapshot()
	parts := make([]string, 0, len(records))

	for _, record := range records {
		parts = append(parts, string(record.viewJSON()))
	}

	return []byte("[" + strings.Join(parts, ",") + "]")
}

func Running(work *Work, key string) bool {
	work.mu.Lock()
	defer work.mu.Unlock()

	return work.running[key]
}

func RecordOf(work *Work, key string) Record {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)

	return *record
}

func MoveJira(work *Work, key string, move jira.Move) {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)
	work.moveJira(work.held(), record, move)
}

func IsProtected(work *Work, key, branch string) bool {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)
	copied := *record.lead()
	copied.Branch = branch

	return work.isProtected(&copied)
}

func RepoOf(work *Work, key string) string {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)

	return work.repoOf(record.lead())
}

const MaxBuildRepos = maxBuildRepos

func LegFor(record *Record, repo string) (*Leg, bool) { return record.legFor(repo) }

func DecodeRecord(data []byte) (*Record, bool) {
	parsed, err := js.Parse(data)
	if err != nil {
		return nil, false
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return nil, false
	}

	return decodeRecord(data, object)
}

func LoadedKeys(runsDir string) []string {
	records := loadRecords(runsDir)
	keys := make([]string, 0, len(records))

	for _, record := range records {
		keys = append(keys, record.Key)
	}

	return keys
}

func ReviewDue(policy string, opened, withCommits int, moved bool) bool {
	return reviewDue(policy, opened, withCommits, moved)
}

func Merged(record *Record) bool { return merged(record) }

func RefusedAllOf(record *Record) string { return errorText(refusedAll(record, nil)) }

func LegRules(record *Record) *js.Object {
	legs := make([]any, 0, len(record.Repos))

	for _, leg := range record.Repos {
		_, quiet := fixQuiet(record.Key, record.State, leg)
		_, settledNot := cleanupQuiet(record.State, leg)
		kept := openElsewhere(record, leg) != nil

		canClean := !settledNot
		if kept {
			canClean = false
		}

		rules := js.NewObject()
		rules.Set("checksFailing", !quiet)
		rules.Set("canClean", canClean)
		rules.Set("keptForOthers", kept)
		legs = append(legs, rules)
	}

	out := js.NewObject()
	out.Set("openable", openable(record))
	out.Set("merged", merged(record))
	out.Set("legs", legs)

	return out
}

func WriteBrief(record *Record, slot *Leg) error { return writeBrief(record, slot, slot) }

func CheckPRBody(path string, data []byte) error { return checkPRBody(path, data) }

func FallbackBody(subjects string) string { return fallbackBody(subjects) }

const MaxPRBodyBytes = maxPRBodyBytes

func ReadPRBody(path string) (string, bool, error) { return readPRBody(path) }

func LegView(leg *Leg) *LegRun { return leg.view() }

func AdvisorOf(work *Work, key string) string {
	work.mu.Lock()
	defer work.mu.Unlock()

	record, _ := work.runs.Get(key)

	return work.advisorOf(record)
}
