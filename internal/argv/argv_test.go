package argv_test

import (
	"bytes"
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/argv"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const shellTimeout = 10 * time.Second

const (
	randomCases     = 300
	maxRandomWords  = 6
	maxRandomUnits  = 40
	randomSeedFirst = 7
	randomSeedLast  = 11
)

func hostileWords() []string {
	return []string{
		"", " ", "it's", `say "hi"`, "$(whoami)", "`id`", "${HOME}", "$HOME", "a;rm -rf ~",
		"a && b", "a|b", "a\nb", "line one\nline two\n", "\ttab", "--", "-rf",
		"--dangerously-skip-permissions", "~", "~root", "*", "?", "[a]", "{a,b}", "!", "!!",
		"#comment", "a#b", "=cmd", "%1", "\\", `a\'b`, `\\'`, "'", "''", `'\''`, "\x1b[31mred",
		"\r", "\u00e9\u65e5\u672c", "\u202eevil", "a\x7fb", "../../etc/passwd", "/tmp/it's here",
		strings.Repeat("long ", 2000), "\xff\xfe", "(a)", "<in", ">out", "a&", "a^b",
		`{"advisorModel":"fable"}`,
	}
}

func TestShellLineKeepsPlainWordsBare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		words []string
		want  string
	}{
		{"a command", []string{"claude", "--name", "PROJ-1893"}, "claude --name PROJ-1893"},
		{"a path", []string{"cd", "/tmp/a.b_c"}, "cd /tmp/a.b_c"},
		{"an empty word", []string{"printf", ""}, "printf ''"},
		{"a quote", []string{"cd", "/tmp/it's here"}, `cd '/tmp/it'\''s here'`},
		{"a backslash", []string{`a\b`}, `'a'\\'b'`},
		{"a dollar", []string{"$(id)"}, "'$(id)'"},
		{
			"an advisor's settings",
			[]string{"--settings", `{"advisorModel":"fable"}`},
			`--settings '{"advisorModel":"fable"}'`,
		},
		{"nothing", []string{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := argv.ShellLine(tt.words)
			if got != tt.want {
				t.Errorf("ShellLine(%q) = %q, want %q", tt.words, got, tt.want)
			}
		})
	}
}

func TestShellLineRoundTripsThroughSh(t *testing.T) {
	t.Parallel()

	for _, word := range hostileWords() {
		words := []string{"before", word, "after"}

		got := throughShell(t, "/bin/sh", words)
		if !slices.Equal(got, words) {
			t.Errorf("%q came back as %q", words, got)
		}
	}
}

func TestShellLineRoundTripsRandomWords(t *testing.T) {
	t.Parallel()

	shells := []string{"/bin/sh", "/bin/dash", "/bin/bash", "/bin/zsh"}

	for _, shell := range shells {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()

			_, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s is not on this machine", shell)
			}

			for seed := uint64(randomSeedFirst); seed <= randomSeedLast; seed++ {
				words := randomCase(&sequence{state: seed})

				got := throughShell(t, shell, words)
				if !slices.Equal(got, words) {
					t.Errorf("seed %d: %q came back as %q", seed, words, got)
				}
			}
		})
	}
}

func TestShellLineRoundTripsThroughFish(t *testing.T) {
	t.Parallel()

	fish, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish is not on this machine")
	}

	for _, word := range hostileWords() {
		words := []string{"before", word, "after"}

		got := throughShell(t, fish, words)
		if !slices.Equal(got, words) {
			t.Errorf("%q came back as %q", words, got)
		}
	}
}

func TestShellLineIsOneTokenPerWord(t *testing.T) {
	t.Parallel()

	random := &sequence{state: 1}

	for range randomCases {
		words := randomCase(random)

		got := throughShell(t, "/bin/sh", words)
		if len(got) != len(words) {
			t.Fatalf("%q gave %d words, want %d", words, len(got), len(words))
		}
	}
}

type sequence struct {
	state uint64
}

func (s *sequence) next() uint64 {
	s.state = s.state*6364136223846793005 + 1442695040888963407

	return s.state >> 33
}

func randomCase(random *sequence) []string {
	alphabet := [...]rune{
		' ', '\t', '\n', '\'', '"', '\\', '$', '`', '!', '#', '&', ';', '|', '<', '>', '(', ')',
		'{', '}', '[', ']', '*', '?', '~', '=', '%', '^', ',', ':', '@', '+', '-', '.', '/',
		'_', 'a', 'Z', '0', '9', '\u00e9', '\u65e5', '\u202e', '\x1b',
	}
	words := make([]string, 1+random.next()%maxRandomWords)

	for index := range words {
		runes := make([]rune, random.next()%maxRandomUnits)
		for at := range runes {
			runes[at] = alphabet[random.next()%uint64(len(alphabet))]
		}

		words[index] = string(runes)
	}

	return words
}

func throughShell(t *testing.T, shell string, words []string) []string {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), testtime.Scaled(shellTimeout))
	defer cancel()

	script := `printf '%s\0' ` + argv.ShellLine(words)
	if strings.HasSuffix(shell, "fish") {
		script = `printf '%s\x00' ` + argv.ShellLine(words)
	}

	command := exec.CommandContext(ctx, shell, "-c", script)

	var stdout, stderr bytes.Buffer

	command.Stdout = &stdout
	command.Stderr = &stderr

	err := command.Run()
	if err != nil {
		t.Fatalf("%s: %v: %s", shell, err, stderr.String())
	}

	out := stdout.String()

	if len(words) == 0 {
		return []string{}
	}

	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
}

func TestPastableRefusesWhatALineEditorActsOn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		text     string
		pastable bool
	}{
		{"plain", "/work/it's here $(id)", true},
		{"beyond ASCII", "/work/\u00e9\u65e5", true},
		{"empty", "", true},
		{"Ctrl-U", "a\x15b", false},
		{"newline", "a\nb", false},
		{"escape", "a\x1b[2Jb", false},
		{"tab", "a\tb", false},
		{"NUL", "a\x00b", false},
		{"DEL", "a\x7fb", false},
		{"C1 next line", "a\u0085b", false},
		{"C1 CSI", "a\u009bb", false},
		{"right-to-left override", "a\u202eb", false},
		{"left-to-right isolate", "a\u2066b", false},
		{"pop directional isolate", "a\u2069b", false},
		{"right-to-left mark", "a\u200fb", false},
		{"Arabic letter mark", "a\u061cb", false},
		{"not UTF-8", "a\xffb", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := argv.Pastable(tt.text); got != tt.pastable {
				t.Errorf("Pastable(%q) = %v, want %v", tt.text, got, tt.pastable)
			}
		})
	}
}

func TestAPastableLineIsPrintableASCIIOnly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		line     string
		pastable bool
	}{
		{"plain", `cd '/work/it'\''s here' && claude --name PROJ-1`, true},
		{"every printable byte", " !~", true},
		{"empty", "", true},
		{"a letter beyond ASCII", "cd /work/x\u0112touch pwned", false},
		{"a line separator", "cd /work/x\u2028y", false},
		{"a tab", "cd /work/x\ty", false},
		{"DEL", "cd /work/x\x7f", false},
		{"a byte that is not UTF-8", "cd /work/x\xff", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := argv.PastableLine(tt.line); got != tt.pastable {
				t.Errorf("PastableLine(%q) = %v, want %v", tt.line, got, tt.pastable)
			}
		})
	}
}

func TestInvisibleCharactersAreFound(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		chars     []rune
		invisible bool
	}{
		{"zero-width space", []rune{0x200b}, true},
		{"zero-width non-joiner and joiner", []rune{0x200c, 0x200d}, false},
		{"emoji presentation selector", []rune{0xfe0f}, false},
		{"word joiner and invisible operators", []rune{0x2060, 0x2061, 0x2064}, true},
		{"byte order mark", []rune{0xfeff}, true},
		{"tag characters", []rune{0xe0000, 0xe0041, 0xe007f}, true},
		{"soft hyphen", []rune{0x00ad}, true},
		{"combining grapheme joiner", []rune{0x034f}, true},
		{"Hangul fillers", []rune{0x115f, 0x1160, 0x3164, 0xffa0}, true},
		{"Mongolian vowel separator", []rune{0x180e}, true},
		{"variation selectors", []rune{0xfe00, 0xfe0e, 0xe0100, 0xe01ef}, true},
		{"letters", []rune{'a', 0x00e9, 0x0112}, false},
		{"next to a range", []rune{
			0x00ac, 0x00ae, 0x034e, 0x0350, 0x115e, 0x1161, 0x180d, 0x180f, 0x200a, 0x200e,
			0x205f, 0x2065, 0x3163, 0x3165, 0xfdff, 0xfe0f, 0xfe10, 0xfefe, 0xff00, 0xff9f, 0xffa1,
			0xe0080, 0xe00ff, 0xe01f0,
		}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, char := range tt.chars {
				if argv.Invisible(char) != tt.invisible {
					t.Errorf("U+%04X: invisible %v, want %v", char, !tt.invisible, tt.invisible)
				}
			}
		})
	}
}
