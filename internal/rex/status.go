package rex

import (
	"fmt"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// Rex keeps at most this many status records per terminal.
const maxStatusRecords = 64

// parseStatus reads program_status's reply: the root record, or nil when there is none.
func parseStatus(raw []byte) (*termapp.Status, error) {
	object, err := readObject(raw)
	if err != nil {
		return nil, err
	}

	records, err := listField(object, "records")
	if err != nil {
		return nil, err
	}

	if len(records) > maxStatusRecords {
		return nil, fmt.Errorf("%w: %d records, at most %d", ErrTooMany, len(records),
			maxStatusRecords)
	}

	var root *termapp.Status

	for index, entry := range records {
		record, isObject := entry.(*js.Object)
		if !isObject {
			return nil, shapeError("record %d is not an object", index)
		}

		if _, child := record.Get("id"); child {
			continue
		}

		if root != nil {
			return nil, shapeError("record %d is a second record without an id", index)
		}

		root, err = readStatus(record)
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", index, err)
		}
	}

	return root, nil
}

func readStatus(record *js.Object) (*termapp.Status, error) {
	state, err := stringField(record, "state")
	if err != nil {
		return nil, err
	}

	kind, err := optionalString(record, "kind")
	if err != nil {
		return nil, err
	}

	message, err := optionalString(record, "msg")
	if err != nil {
		return nil, err
	}

	app, err := appOf(record)
	if err != nil {
		return nil, err
	}

	updated, err := timeField(record, "updated_at")
	if err != nil {
		return nil, err
	}

	pid, name, err := readOwner(record)
	if err != nil {
		return nil, err
	}

	return &termapp.Status{
		State: state, Kind: kind, Message: message, App: app, OwnerPID: pid, OwnerName: name,
		UpdatedAt: updated,
	}, nil
}

// A record that names no app of its own belongs to the nearest parent that does.
func appOf(record *js.Object) (string, error) {
	app, err := optionalString(record, "app")
	if err != nil || app != "" {
		return app, err
	}

	return optionalString(record, "effective_app")
}

func timeField(object *js.Object, key string) (float64, error) {
	text, err := stringField(object, key)
	if err != nil {
		return 0, err
	}

	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return 0, shapeError("%s is not an RFC 3339 time", key)
	}

	return float64(parsed.UnixMilli()), nil
}

func readOwner(record *js.Object) (float64, string, error) {
	owner := member(record, "owner")
	if owner == nil {
		return 0, "", nil
	}

	object, isObject := owner.(*js.Object)
	if !isObject {
		return 0, "", shapeError("owner is not an object")
	}

	pid, err := countField(object, "pid")
	if err != nil {
		return 0, "", err
	}

	name, err := optionalString(object, "name")
	if err != nil {
		return 0, "", err
	}

	return float64(pid), name, nil
}
