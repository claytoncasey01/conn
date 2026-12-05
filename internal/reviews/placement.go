package reviews

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	// MaxDiffBytes is the most of a diff that is read.
	MaxDiffBytes = 8 << 20

	outsideHeading = "**Outside this PR's diff** (GitHub can't attach these as line comments, " +
		"so they're here instead):"

	devNull = "/dev/null"
)

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Position is where a line comment lands: a line of a file, on one side.
type Position struct {
	Path string
	Line int64
	Side string
}

type diffReader struct {
	positions map[Position]bool
	path      string
	oldLine   int64
	newLine   int64
	oldLeft   int64
	newLeft   int64
}

// Positions is every position GitHub accepts a comment on in diff.
func Positions(diff string) map[Position]bool {
	if len(diff) > MaxDiffBytes {
		diff = diff[:MaxDiffBytes]
	}

	reader := diffReader{positions: map[Position]bool{}}

	for line := range strings.SplitSeq(diff, "\n") {
		reader.take(strings.TrimSuffix(line, "\r"))
	}

	return reader.positions
}

// Inline reports, for each finding in order, whether it is a position in the diff.
func Inline(findings []Finding, positions map[Position]bool) []bool {
	inline := make([]bool, len(findings))

	for index, finding := range findings {
		place := Position{Path: finding.Path, Line: finding.Line, Side: finding.Side}
		inline[index] = positions[place]
	}

	return inline
}

// ReviewBody is the summary and, after it, each finding that is not posted inline.
func ReviewBody(summary string, outside []Finding) string {
	if len(outside) == 0 {
		return summary
	}

	lines := []string{
		strings.TrimRightFunc(summary, unicode.IsSpace), "", "---", "", outsideHeading, "",
	}

	for _, finding := range outside {
		lines = append(lines,
			"**"+finding.Path+":"+strconv.FormatInt(finding.Line, 10)+"**", "", finding.Body, "")
	}

	return strings.Join(lines, "\n")
}

func (reader *diffReader) take(line string) {
	if reader.oldLeft > 0 || reader.newLeft > 0 {
		reader.takeBody(line)

		return
	}

	if raw, found := strings.CutPrefix(line, "+++ "); found {
		reader.path = newPath(raw)

		return
	}

	reader.takeHunkHeader(line)
}

func (reader *diffReader) takeHunkHeader(line string) {
	match := hunkHeader.FindStringSubmatch(line)
	if match == nil {
		return
	}

	reader.oldLine, reader.oldLeft = hunkSide(match[1], match[2])
	reader.newLine, reader.newLeft = hunkSide(match[3], match[4])
}

func (reader *diffReader) takeBody(line string) {
	switch {
	case strings.HasPrefix(line, `\`):
	case strings.HasPrefix(line, "+"):
		reader.add(reader.newLine, SideRight)
		reader.newLine++
		reader.newLeft--
	case strings.HasPrefix(line, "-"):
		reader.add(reader.oldLine, SideLeft)
		reader.oldLine++
		reader.oldLeft--
	default:
		reader.add(reader.newLine, SideRight)
		reader.add(reader.oldLine, SideLeft)
		reader.newLine++
		reader.oldLine++
		reader.newLeft--
		reader.oldLeft--
	}
}

func (reader *diffReader) add(line int64, side string) {
	if reader.path == "" {
		return
	}

	reader.positions[Position{Path: reader.path, Line: line, Side: side}] = true
}

func hunkSide(start, count string) (int64, int64) {
	first, err := strconv.ParseInt(start, 10, 64)
	if err != nil {
		return 0, 0
	}

	if count == "" {
		return first, 1
	}

	span, err := strconv.ParseInt(count, 10, 64)
	if err != nil {
		return 0, 0
	}

	return first, span
}

func newPath(raw string) string {
	path := strings.TrimSpace(raw)
	if path == devNull {
		return ""
	}

	return strings.TrimPrefix(path, "b/")
}
