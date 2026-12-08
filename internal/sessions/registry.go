// Package sessions is the live session list: Claude Code's registered sessions and transcripts.
package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

const surrogatePair = 2

const (
	regBusy    = "busy"
	regWaiting = "waiting"
	regIdle    = "idle"
)

var procLine = regexp.MustCompile(`^(\d+)[` + js.SpaceClass + `]+(\d+)[` + js.SpaceClass +
	`]+([^\n\r\x{2028}\x{2029}]*)$`)

// Reg is a session as the CLI registers it: one JSON file per process.
type Reg struct {
	PID        float64
	SessionID  string
	Cwd        string
	Name       *string
	Status     string
	WaitingFor *string
	StartedAt  *float64
	UpdatedAt  *float64
	// A new value of StatusUpdatedAt is a new prompt.
	StatusUpdatedAt *float64
	Version         *string
}

func (r Reg) status() string {
	switch r.Status {
	case regBusy, regWaiting:
		return r.Status
	}

	return regIdle
}

func (r Reg) name() string {
	if r.Name != nil {
		if *r.Name != "" {
			return *r.Name
		}
	}

	return js.Cut(r.SessionID, sessionIDShown)
}

func (r Reg) key() string { return js.Number(r.PID) }

func (r Reg) changed(next Reg) bool {
	if r.Status != next.Status {
		return true
	}

	if !sameText(r.WaitingFor, next.WaitingFor) {
		return true
	}

	if !sameText(r.Name, next.Name) {
		return true
	}

	if !sameNumber(r.UpdatedAt, next.UpdatedAt) {
		return true
	}

	return !sameNumber(r.StatusUpdatedAt, next.StatusUpdatedAt)
}

func sameText(left, right *string) bool {
	if left == nil {
		return right == nil
	}

	if right == nil {
		return false
	}

	return *left == *right
}

func sameNumber(left, right *float64) bool {
	if left == nil {
		return right == nil
	}

	if right == nil {
		return false
	}

	return *left == *right
}

func parseReg(data []byte) (Reg, bool) {
	parsed, err := js.Parse([]byte(js.DecodeUTF8(data, false)))
	if err != nil {
		return Reg{}, false
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return Reg{}, false
	}

	reg := Reg{
		PID: 0, SessionID: "", Cwd: "", Name: optionalText(object, "name"), Status: "",
		WaitingFor: optionalText(object, "waitingFor"),
		StartedAt:  optionalNumber(object, "startedAt"),
		UpdatedAt:  optionalNumber(object, "updatedAt"), StatusUpdatedAt: nil,
		Version: optionalText(object, "version"),
	}
	reg.StatusUpdatedAt = optionalNumber(object, "statusUpdatedAt")

	pid, _ := object.Get("pid")
	sessionID, _ := object.Get("sessionId")
	cwd, _ := object.Get("cwd")
	status, _ := object.Get("status")

	var valid [3]bool

	reg.PID, valid[0] = pid.(float64)
	reg.SessionID, valid[1] = sessionID.(string)
	reg.Cwd, valid[2] = cwd.(string)
	reg.Status, _ = status.(string)

	return reg, valid == [3]bool{true, true, true}
}

func optionalText(object *js.Object, key string) *string {
	value, _ := object.Get(key)

	text, ok := value.(string)
	if !ok {
		return nil
	}

	return &text
}

func optionalNumber(object *js.Object, key string) *float64 {
	value, _ := object.Get(key)

	number, ok := value.(float64)
	if !ok {
		return nil
	}

	return &number
}

// The order is the file system's, as readdirSync gives it; os.ReadDir would sort by name.
func listDir(dir string) []string {
	folder, err := os.Open(dir)
	if err != nil {
		return nil
	}

	defer func() { _ = folder.Close() }()

	names, err := folder.Readdirnames(-1)
	if err != nil {
		return nil
	}

	return names
}

// Proc is one process as ps lists it.
type Proc struct {
	PPID float64
	Comm string
	Path string
}

func parseProcs(out string) map[float64]Proc {
	procs := map[float64]Proc{}

	for line := range strings.SplitSeq(out, "\n") {
		match := procLine.FindStringSubmatch(js.Trim(line))
		if match == nil {
			continue
		}

		pid, _ := strconv.ParseFloat(match[1], 64)
		ppid, _ := strconv.ParseFloat(match[2], 64)
		procs[pid] = Proc{PPID: ppid, Comm: nodeBase(match[3]), Path: match[3]}
	}

	return procs
}

func nodeBase(path string) string {
	trimmed := strings.TrimRight(path, "/")

	return trimmed[strings.LastIndexByte(trimmed, '/')+1:]
}

// Every UTF-16 unit that is not an ASCII letter or digit becomes '-', so U+10000 and up become two.
func slug(cwd string) string {
	var builder strings.Builder

	for _, char := range cwd {
		if isAlphanumeric(char) {
			builder.WriteRune(char)

			continue
		}

		builder.WriteString(strings.Repeat("-", utf16Len(char)))
	}

	return builder.String()
}

func utf16Len(char rune) int {
	if char > maxBMP {
		return surrogatePair
	}

	return 1
}

func isAlphanumeric(char rune) bool {
	if char >= 'a' {
		return char <= 'z'
	}

	if char >= 'A' {
		return char <= 'Z'
	}

	if char >= '0' {
		return char <= '9'
	}

	return false
}

func transcriptOf(projects, cwd, sessionID string) string {
	name := sessionID + ".jsonl"

	direct := filepath.Join(projects, slug(cwd), name)
	if exists(direct) {
		return direct
	}

	for _, folder := range listDir(projects) {
		path := filepath.Join(projects, folder, name)
		if exists(path) {
			return path
		}
	}

	return ""
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return data, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}

	return info.IsDir()
}
