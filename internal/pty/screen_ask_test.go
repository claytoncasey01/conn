package pty_test

import (
	"compress/gzip"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
)

const readScreenLines = 80

const (
	drawnColumns  = pty.MaxColumns
	maxDrawnWidth = drawnColumns / 2
)

func recordedAsks(t *testing.T) []any {
	t.Helper()

	file, err := os.Open("../../testdata/answers/ask/ask.json.gz")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = file.Close() }()

	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}

	parsed, err := js.Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	object, _ := parsed.(*js.Object)
	cases, _ := object.Get("cases")
	rows, _ := cases.([]any)

	return rows
}

func field(value any, key string) any {
	object, _ := value.(*js.Object)
	got, _ := object.Get(key)

	return got
}

func sameJSON(t *testing.T, got, want any) bool {
	t.Helper()

	parsed, err := js.Parse(js.Marshal(got))
	if err != nil {
		t.Fatal(err)
	}

	return js.Stringify(parsed) == js.Stringify(want)
}

func drawable(text string) bool {
	for _, char := range text {
		if char == '\n' {
			continue
		}

		if !unicode.IsGraphic(char) {
			return false
		}

		if unicode.In(char, unicode.Mn, unicode.Me, unicode.Cf, unicode.Zl, unicode.Zp) {
			return false
		}
	}

	return true
}

func fits(lines []string) bool {
	if len(lines) > readScreenLines {
		return false
	}

	for _, line := range lines {
		if utf8.RuneCountInString(line) > maxDrawnWidth {
			return false
		}
	}

	return true
}

func drawn(lines []string) []byte {
	var stream strings.Builder

	stream.WriteString("\x1b[?1049h\x1b[2J\x1b[H")

	for index, line := range lines {
		stream.WriteString("\x1b[" + strconv.Itoa(index+1) + ";1H")
		stream.WriteString("\x1b[38;5;246m" + line + "\x1b[39m")
	}

	return []byte(stream.String())
}

const (
	skipCarriageReturn = "a carriage return"
	skipTab            = "a tab"
	skipSeparator      = "a line or paragraph separator"
	skipBidi           = "a bidirectional control"
	skipOther          = "another control or a character drawn in no cell"
	skipSize           = "more than 80 lines or a line too wide"
)

func skipReason(text string) string {
	switch {
	case strings.ContainsRune(text, '\r'):
		return skipCarriageReturn
	case strings.ContainsRune(text, '\t'):
		return skipTab
	case strings.ContainsFunc(text, separator):
		return skipSeparator
	case strings.ContainsFunc(text, bidiControl):
		return skipBidi
	case !drawable(text):
		return skipOther
	case !fits(strings.Split(text, "\n")):
		return skipSize
	}

	return ""
}

func separator(char rune) bool { return unicode.In(char, unicode.Zl, unicode.Zp) }

func bidiControl(char rune) bool {
	if char >= '\u202a' {
		if char <= '\u202e' {
			return true
		}
	}

	if char >= '\u2066' {
		return char <= '\u2069'
	}

	return false
}

func modelText(t *testing.T, text string) string {
	t.Helper()

	screen := newScreen(t, drawnColumns, readScreenLines)
	screen.Feed(drawn(strings.Split(text, "\n")))

	return ask.ScreenText(screen.Lines(readScreenLines))
}

func parsed(screen string, stamp float64) any {
	found := ask.Parse(screen, stamp)
	if found == nil {
		return nil
	}

	return found
}

func TestScreenReadsRecordedAsksAlike(t *testing.T) {
	t.Parallel()

	compared, comparedWithoutBidi := 0, 0
	skipped := map[string]int{}

	for index, row := range recordedAsks(t) {
		text, _ := field(row, "screen").(string)
		stamp, _ := field(row, "stamp").(float64)

		reason := skipReason(text)
		if reason == skipBidi {
			if checkWithoutBidi(t, index, text, stamp, field(row, "parse")) {
				comparedWithoutBidi++
			}
		}

		if reason != "" {
			skipped[reason]++

			continue
		}

		modelled := modelText(t, text)
		compared++

		if !sameJSON(t, parsed(modelled, stamp), field(row, "parse")) {
			t.Errorf("case %d Parse\n got  %s\n want %s\n text %q\n model %q", index,
				js.Marshal(parsed(modelled, stamp)), js.Stringify(field(row, "parse")), text,
				modelled)
		}

		if !sameJSON(t, ask.Unread(modelled, stamp), field(row, "unread")) {
			t.Errorf("case %d Unread differs\n text %q\n model %q", index, text, modelled)
		}

		if ask.PromptState(modelled) != field(row, "prompt") {
			t.Errorf("case %d PromptState = %s, want %v", index, ask.PromptState(modelled),
				field(row, "prompt"))
		}
	}

	if compared < minRecordedCompared {
		t.Fatalf("compared %d recorded screens, want at least %d", compared, minRecordedCompared)
	}

	t.Logf("compared %d recorded screens, and %d without their bidirectional controls; "+
		"not drawn as recorded, by reason: %v", compared, comparedWithoutBidi, skipped)
}

const minRecordedCompared = 1393

func checkWithoutBidi(t *testing.T, index int, text string, stamp float64, want any) bool {
	t.Helper()

	stripped := strings.Map(func(char rune) rune {
		if bidiControl(char) {
			return -1
		}

		return char
	}, text)

	if skipReason(stripped) != "" {
		return false
	}

	modelled := modelText(t, stripped)
	if !sameJSON(t, parsed(modelled, stamp), want) {
		t.Errorf("case %d without its bidirectional controls, Parse\n got  %s\n want %s", index,
			js.Marshal(parsed(modelled, stamp)), js.Stringify(want))
	}

	return true
}

func TestScreenReadsCapturedClaudePrompts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		file string
		want ask.Ask
	}{
		{"claude-permission.bin", ask.Ask{
			Kind: ask.KindPermission, ID: "", Title: "Bash command", Text: "touch conn-probe.txt",
			Options: []ask.Option{
				{Key: "1", Label: "Yes", Role: ask.RoleAllow},
				{Key: "4", Label: "No", Role: ask.RoleDeny},
			},
			Since: 0,
		}},
		{"claude-question.bin", ask.Ask{
			Kind: ask.KindQuestion, ID: "", Title: "Red or blue?", Text: "",
			Options: []ask.Option{
				{Key: "1", Label: "Red", Role: ask.RolePick},
				{Key: "2", Label: "Blue", Role: ask.RolePick},
			},
			Since: 0,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile("testdata/screen/" + tt.file)
			if err != nil {
				t.Fatal(err)
			}

			screen := newScreen(t, 80, 24)
			screen.Feed(data)

			lines := screen.Lines(readScreenLines)

			found := ask.Parse(ask.ScreenText(lines), 0)
			if found == nil {
				t.Fatalf("no ask read from\n%s", strings.Join(lines, "\n"))
			}

			if found.Kind != tt.want.Kind {
				t.Errorf("Kind = %q, want %q", found.Kind, tt.want.Kind)
			}

			if found.Title != tt.want.Title {
				t.Errorf("Title = %q, want %q", found.Title, tt.want.Title)
			}

			if found.Text != tt.want.Text {
				t.Errorf("Text = %q, want %q", found.Text, tt.want.Text)
			}

			if !slices.Equal(found.Options, tt.want.Options) {
				t.Errorf("Options = %+v, want %+v", found.Options, tt.want.Options)
			}
		})
	}
}
