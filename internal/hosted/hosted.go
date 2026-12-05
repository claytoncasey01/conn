// Package hosted keeps the record of the sessions Conn hosts, so a relaunch brings them back.
package hosted

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/sessionarg"
)

// The owners of a hosted session: the module that started it, and whose check resumes it.
const (
	OwnerOpenWork = "openwork"
	OwnerReviews  = "reviews"
	OwnerMyPrs    = "myprs"
	OwnerHistory  = "history"
)

const (
	// FileName is the record's file in the data folder.
	FileName = "hosted.json"

	maxNameBytes = 1 << 10
	maxDirBytes  = 4 << 10
	// JSON writes "<", ">", "&" and control bytes as \u00XX.
	maxEscapedBytes = 6
	maxRecordBytes  = maxEscapedBytes*(maxNameBytes+maxDirBytes) + 1<<10
	fileVersion     = 1
)

// MaxRecords is the most records the file holds, and the most sessions Resume starts.
func MaxRecords() int { return pty.DefaultLimits().MaxSessions }

func maxFileBytes() int64 { return int64(MaxRecords()*maxRecordBytes + 1<<10) }

var (
	// ErrBadRecord is a record Conn would not have written; each problem wraps it.
	ErrBadRecord = errors.New("not a hosted session record")
	// ErrBadFile is a record file Conn would not have written.
	ErrBadFile = errors.New("not a hosted sessions file")
)

// Record is one hosted session as the file keeps it: ids and names only.
type Record struct {
	ID              string `json:"id"`
	Owner           string `json:"owner"`
	Name            string `json:"name"`
	Dir             string `json:"dir"`
	ClaudeSessionID string `json:"claudeSessionId"`
}

// CheckRecord is every problem with record, each wrapping ErrBadRecord, or nil.
func CheckRecord(record Record) error {
	var problems []error

	bad := func(what string) {
		problems = append(problems, fmt.Errorf("%w: %s", ErrBadRecord, what))
	}

	_, err := pty.ParseID(record.ID)
	if err != nil {
		bad("the id is not one a host issues")
	}

	if !slices.Contains(owners(), record.Owner) {
		bad("the owner is not a module that starts sessions")
	}

	problems = append(problems, checkName(record.Name)...)
	problems = append(problems, checkDir(record.Dir)...)

	if record.ClaudeSessionID != "" {
		if !sessionarg.IsSessionID(record.ClaudeSessionID) {
			bad("Claude's session id is not a UUID")
		}
	}

	return errors.Join(problems...)
}

func checkName(name string) []error {
	if name == "" {
		return []error{fmt.Errorf("%w: the session has no name", ErrBadRecord)}
	}

	if len(name) > maxNameBytes {
		return []error{fmt.Errorf("%w: the name is %d bytes, more than %d", ErrBadRecord,
			len(name), maxNameBytes)}
	}

	return nil
}

func checkDir(dir string) []error {
	if len(dir) > maxDirBytes {
		return []error{fmt.Errorf("%w: the folder is %d bytes, more than %d", ErrBadRecord,
			len(dir), maxDirBytes)}
	}

	if !filepath.IsAbs(dir) {
		return []error{fmt.Errorf("%w: the folder is not an absolute path", ErrBadRecord)}
	}

	if filepath.Clean(dir) != dir {
		return []error{fmt.Errorf("%w: the folder is not a clean path", ErrBadRecord)}
	}

	return nil
}

func owners() []string {
	return []string{OwnerOpenWork, OwnerReviews, OwnerMyPrs, OwnerHistory}
}
