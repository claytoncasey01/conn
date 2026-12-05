package reviews

import (
	"regexp"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

var (
	// InvisibleText are what UnsafeText leaves: C1 controls and zero-width characters.
	InvisibleText = regexp.MustCompile(`[\x{0080}-\x{009f}\x{200b}-\x{200d}\x{feff}]`)
	lineEnds      = regexp.MustCompile("\r\n|[\r\u2028\u2029]")
	blankRun      = regexp.MustCompile(`\n{3,}`)
)

// CleanMultiline makes text written by a model safe to show with its lines.
func CleanMultiline(text string) string {
	unified := strings.ReplaceAll(lineEnds.ReplaceAllString(text, "\n"), "\t", " ")
	lines := strings.Split(unified, "\n")

	for index, line := range lines {
		lines[index] = InvisibleText.ReplaceAllString(UnsafeText.ReplaceAllString(line, ""), "")
	}

	return js.Trim(blankRun.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}
