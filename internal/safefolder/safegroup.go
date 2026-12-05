package safefolder

// Every doubt counts as shared: an unreadable file, a line not read cleanly, another member.

import (
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
)

const (
	groupFile           = "/etc/group"
	passwdFile          = "/etc/passwd"
	maxAccountFileBytes = 1 << 20
	maxAccountLines     = 10_000
	groupFields         = 4
	passwdFields        = 7
	groupNameField      = 0
	groupPasswordField  = 1
	groupIDField        = 2
	groupMembersField   = 3
	passwdNameField     = 0
	passwdUIDField      = 2
	passwdGroupField    = 3
	commentMark         = "#"
)

// Person is who runs Conn, as the folder check needs it, read once per request (WhoRuns).
type Person struct {
	uid    int
	gid    int
	name   string
	groups string
	passwd string
}

// WhoRuns is the person running Conn, its two files read now.
func WhoRuns() Person {
	return whoRunsWith(readAccountFile, currentName)
}

func whoRunsWith(read func(path string) string, name func() string) Person {
	return Person{
		uid: os.Getuid(), gid: os.Getgid(), name: name(), groups: read(groupFile),
		passwd: read(passwdFile),
	}
}

func currentName() string {
	current, err := user.Current()
	if err != nil {
		return ""
	}

	return current.Username
}

func readAccountFile(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}

	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxAccountFileBytes+1))
	if err != nil {
		return ""
	}

	if len(data) > maxAccountFileBytes {
		return ""
	}

	return string(data)
}

func privateGroup(who Person, gid uint32) bool {
	if int64(gid) != int64(who.gid) {
		return false
	}

	if who.name == "" {
		return false
	}

	wanted := strconv.FormatUint(uint64(gid), 10)

	listed, alone := groupLinesAlone(who.groups, wanted, who.name)
	if !listed {
		return false
	}

	if !alone {
		return false
	}

	return passwdAlone(who.passwd, wanted, who)
}

func accountLines(text string) ([]string, bool) {
	if text == "" {
		return nil, false
	}

	lines := strings.Split(text, "\n")
	if len(lines) > maxAccountLines {
		return nil, false
	}

	kept := make([]string, 0, len(lines))

	for _, line := range lines {
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, commentMark) {
			continue
		}

		kept = append(kept, line)
	}

	return kept, true
}

// A reader more lenient than this one (glibc reads +20 as 20) could take the field as the id.
func mayBeID(field, wanted string) bool {
	trimmed := strings.Trim(field, " \t\r")
	trimmed = strings.TrimPrefix(strings.TrimPrefix(trimmed, "+"), "-")

	unpadded := strings.TrimLeft(trimmed, "0")
	if unpadded == "" {
		unpadded = "0"
	}

	return unpadded == wanted
}

func clean(fields []string, fieldsWanted int, strict []int, idField int, wanted string) bool {
	if len(fields) != fieldsWanted {
		return false
	}

	if strings.Contains(strings.Join(fields, ":"), "\r") {
		return false
	}

	for _, index := range strict {
		if strings.ContainsAny(fields[index], " \t") {
			return false
		}
	}

	return fields[idField] == wanted
}

func groupStrict() []int {
	return []int{groupNameField, groupPasswordField, groupIDField, groupMembersField}
}

func passwdStrict() []int { return []int{passwdNameField, passwdUIDField, passwdGroupField} }

func groupLinesAlone(text, wanted, name string) (bool, bool) {
	lines, readable := accountLines(text)
	if !readable {
		return false, false
	}

	listed := false

	for _, line := range lines {
		fields := strings.Split(line, ":")
		if len(fields) <= groupIDField {
			continue
		}

		if !mayBeID(fields[groupIDField], wanted) {
			continue
		}

		if !clean(fields, groupFields, groupStrict(), groupIDField, wanted) {
			return true, false
		}

		if !groupIsOnly(fields, name) {
			return true, false
		}

		listed = true
	}

	return listed, true
}

func groupIsOnly(fields []string, name string) bool {
	if fields[groupNameField] != name {
		return false
	}

	for member := range strings.SplitSeq(fields[groupMembersField], ",") {
		if member == "" {
			continue
		}

		if member != name {
			return false
		}
	}

	return true
}

func passwdAlone(text, wanted string, who Person) bool {
	lines, readable := accountLines(text)
	if !readable {
		return false
	}

	for _, line := range lines {
		fields := strings.Split(line, ":")
		if len(fields) <= passwdGroupField {
			continue
		}

		if !mayBeID(fields[passwdGroupField], wanted) {
			continue
		}

		if !clean(fields, passwdFields, passwdStrict(), passwdGroupField, wanted) {
			return false
		}

		if fields[passwdNameField] != who.name {
			return false
		}

		if fields[passwdUIDField] != strconv.Itoa(who.uid) {
			return false
		}
	}

	return true
}
