package ask

import (
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

// Parse reads what a session's screen is asking (`cmux read-screen --lines 80`).
func Parse(screen string, statusStamp float64) *Ask {
	lines := dropBorder(trimTail(strings.Split(screen, "\n")))

	if len(lines) > 0 {
		if isFooter(lines[len(lines)-1]) {
			found := dialog(lines, statusStamp)
			if found != nil {
				return found
			}
		}
	}

	if PromptState(screen) == PromptEmpty {
		return build(KindText, "", "", []Option{}, statusStamp)
	}

	return nil
}

func dialog(lines []string, statusStamp float64) *Ask {
	header, want := anchors(lines)

	var picked, permitted *Ask

	if header >= 0 {
		picked = question(lines, header, statusStamp)
	}

	if want >= 0 {
		permitted = permission(lines, want, statusStamp)
	}

	if clean(picked) != clean(permitted) {
		if clean(picked) {
			return picked
		}

		return permitted
	}

	if picked == nil {
		return permitted
	}

	if permitted == nil {
		return picked
	}

	return unknown(lines, statusStamp, max(header-1, lastRuleBefore(lines, want)))
}

func anchors(lines []string) (int, int) {
	header, want := -1, -1

	for index, line := range lines {
		if tabUnderRule(lines, index) {
			header = index

			continue
		}

		if isWant(line) {
			want = index
		}
	}

	return header, want
}

func tabUnderRule(lines []string, index int) bool {
	if !isHeader(lines[index]) {
		return false
	}

	if index == 0 {
		return false
	}

	return isRule(lines[index-1])
}

func clean(found *Ask) bool {
	if found == nil {
		return false
	}

	return found.Kind != KindUnknown
}

func permission(lines []string, want int, statusStamp float64) *Ask {
	top := lastRuleBefore(lines, want)
	bad := func() *Ask { return unknown(lines, statusStamp, top) }

	yes, deny, framed := yesNo(lines, want, top)
	if !framed {
		return bad()
	}

	if top > 0 {
		if js.Trim(lines[top-1]) != "" {
			return bad()
		}
	}

	if slices.ContainsFunc(lines[:top], isDotted) {
		return bad()
	}

	title, text, read := permissionBody(lines[top+1 : want])
	if !read {
		return bad()
	}

	options := []Option{
		{Key: yes.Key, Label: yes.Label, Role: RoleAllow},
		{Key: deny.Key, Label: deny.Label, Role: RoleDeny},
	}

	return build(KindPermission, title, text, options, statusStamp)
}

func yesNo(lines []string, want, top int) (Option, Option, bool) {
	options, end, found := optionBlock(lines, want+1, false)
	if !found {
		return Option{}, Option{}, false
	}

	if !consecutive(options) {
		return Option{}, Option{}, false
	}

	if !onlyFooter(lines, end) {
		return Option{}, Option{}, false
	}

	if top < 0 {
		return Option{}, Option{}, false
	}

	var yes, deny []Option

	for _, option := range options {
		label := strings.Join(option.lines, " ")
		if label == "Yes" {
			yes = append(yes, Option{Key: option.key, Label: label, Role: ""})
		}

		if startsWord(label, "No") {
			deny = append(deny, Option{Key: option.key, Label: label, Role: ""})
		}
	}

	if len(yes) != 1 {
		return Option{}, Option{}, false
	}

	if len(deny) != 1 {
		return Option{}, Option{}, false
	}

	return yes[0], deny[0], true
}

func startsWord(text, word string) bool {
	rest, found := strings.CutPrefix(text, word)
	if !found {
		return false
	}

	if rest == "" {
		return true
	}

	return !wordByte(rest[0])
}

func permissionBody(body []string) (string, string, bool) {
	dots, first, gutters := frameRows(body)
	if !gutters {
		return "", "", false
	}

	if len(dots) != ellipsisRows {
		return "", "", false
	}

	if first < 0 {
		return "", "", false
	}

	if first >= dots[0] {
		return "", "", false
	}

	command := commandLines(body[dots[0]+1 : dots[1]])
	if len(command) == 0 {
		return "", "", false
	}

	note := commandLines(body[dots[1]+1:])
	text := command

	if len(note) > 0 {
		text = append(append(slices.Clone(command), ""), note...)
	}

	return js.Trim(body[first]), strings.Join(text, "\n"), true
}

func frameRows(body []string) ([]int, int, bool) {
	dots := []int{}
	first := -1

	for index, line := range body {
		if js.Trim(line) == "" {
			continue
		}

		if isDotted(line) {
			dots = append(dots, index)
		} else if !strings.HasPrefix(line, " ") {
			return nil, -1, false
		}

		if first < 0 {
			first = index
		}
	}

	return dots, first, true
}

func question(lines []string, header int, statusStamp float64) *Ask {
	bad := func() *Ask { return unknown(lines, statusStamp, header-1) }

	if strings.Count(lines[header], "☐")+strings.Count(lines[header], "☒") > 1 {
		return bad()
	}

	if strings.Contains(lines[header], "✔") {
		return bad()
	}

	firstOption := header + 1
	for firstOption < len(lines) {
		if isOption(lines[firstOption]) {
			break
		}

		if isRule(lines[firstOption]) {
			break
		}

		firstOption++
	}

	title, titled := questionTitle(lines[header+1 : firstOption])
	if !titled {
		return bad()
	}

	picks, read := pickerOptions(lines, firstOption)
	if !read {
		return bad()
	}

	return build(KindQuestion, title, "", picks, statusStamp)
}

func questionTitle(titleLines []string) (string, bool) {
	for _, line := range titleLines {
		if isDotted(line) {
			return "", false
		}

		if isRule(line) {
			return "", false
		}

		if strings.ContainsAny(line, "☐☒✔") {
			return "", false
		}
	}

	if len(titleLines) == 0 {
		return "", false
	}

	if js.Trim(titleLines[0]) != "" {
		return "", false
	}

	title := squash(strings.Join(titleLines, " "))

	return title, title != ""
}

func pickerOptions(lines []string, firstOption int) ([]Option, bool) {
	options, end, found := optionBlock(lines, firstOption, true)
	if !found {
		return nil, false
	}

	if !consecutive(options) {
		return nil, false
	}

	if !onlyFooter(lines, end) {
		return nil, false
	}

	if !pickerTailRows(options) {
		return nil, false
	}

	count := len(options)
	picks := []Option{}

	for index, option := range options {
		if checkbox(option.lines[0]) {
			return nil, false
		}

		if index < count-pickerTail {
			picks = append(picks, Option{Key: option.key, Label: option.lines[0], Role: RolePick})
		}
	}

	return picks, true
}

func pickerTailRows(options []parsed) bool {
	count := len(options)
	if count < minPicker {
		return false
	}

	if !strings.HasPrefix(options[count-pickerTail].lines[0], "Type something") {
		return false
	}

	if !strings.HasPrefix(options[count-1].lines[0], "Chat about this") {
		return false
	}

	return options[count-1].ruled
}

func checkbox(label string) bool {
	for _, mark := range []string{"[ ]", "[x]", "[X]", "[✔]", "[✓]"} {
		if strings.HasPrefix(label, mark) {
			return true
		}
	}

	return false
}
