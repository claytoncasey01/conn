// Package costtest_test holds the screen model to its cost on the largest screen.
package costtest_test

import (
	"errors"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	fullColumns = 1000
	fullRows    = 262
)

const chunkBytes = 32 << 10

const chunkFeedBudget = 20 * time.Millisecond

const feedRuns = 5

const countRounds = 3

const maxTimeAttempts = 5

type costUnit struct {
	name string
	unit string
}

func costUnits() []costUnit {
	wide := string(rune(0x65e5))

	return []costUnit{
		{"text", "abcdefgh"},
		{"wide text", wide + wide},
		{"full reset (RIS)", "\x1bc"},
		{"erase display", "\x1b[2J"},
		{"fill a line, then erase display", "a\x1b[999b\x1b[2J"},
		{"erase below from the top", "\x1b[H\x1b[J"},
		{"erase line", "\x1b[K"},
		{"erase line from the start", "\x1b[1;1H\x1b[2K"},
		{"erase characters", "\x1b[1;1H\x1b[999X"},
		{"erase one character in wide text", "\x1b[1;2H\x1b[X"},
		{"delete characters", "\x1b[1;1H\x1b[999P"},
		{"delete one character in wide text", "\x1b[1;2H\x1b[P"},
		{"insert characters", "\x1b[1;1H\x1b[999@"},
		{"insert one character in wide text", "\x1b[1;2H\x1b[@"},
		{"insert lines", "\x1b[H\x1b[999L"},
		{"delete lines", "\x1b[H\x1b[999M"},
		{"scroll up", "\x1b[999S"},
		{"scroll down", "\x1b[999T"},
		{"line feeds at the bottom", "\x1b[999;1H\n\n\n\n\n\n"},
		{"repeat", "a\x1b[999b"},
		{"repeat wide", wide + "\x1b[999b"},
		{"alternate screen in and out", "\x1b[?1049h\x1b[?1049l"},
		{"alternate screen 47 in and out", "\x1b[?47h\x1b[?47l"},
		{"cursor addressing", "\x1b[99;999Hx"},
		{"long parameters", "\x1b[" + strings.Repeat("9;", 40) + "m"},
		{"titles", "\x1b]0;" + strings.Repeat("t", 100) + "\a"},
		{"C1 controls", "\u009b2J\u009d0;t\u009c"},
	}
}

func chunkOf(unit string) []byte {
	return []byte(strings.Repeat(unit, chunkBytes/len(unit)))
}

func filledScreen(tb testing.TB) *pty.Screen {
	tb.Helper()

	screen, err := pty.NewScreen(pty.Size{Columns: fullColumns, Rows: fullRows})
	if err != nil {
		tb.Fatal(err)
	}

	screen.Feed([]byte(strings.Repeat(string(rune(0x65e5)), fullColumns*fullRows/2)))

	return screen
}

func TestFeedingAChunkCostsLittleAtFullSize(t *testing.T) {
	t.Parallel()

	checkLargestScreen(t)

	budget := testtime.Scaled(chunkFeedBudget * raceSlowdown)

	for _, unit := range costUnits() {
		screen := filledScreen(t)
		chunk := chunkOf(unit.unit)

		allocations := allocationsFeeding(screen, chunk)
		if allocations != 0 {
			t.Errorf("%s: feeding a chunk allocates %v times, want none", unit.name, allocations)
		}

		fastest := fastestFeedWithin(t, chunk, budget)
		if fastest > budget {
			t.Errorf("%s: feeding a chunk took %v, more than %v", unit.name, fastest, budget)
		}
	}
}

// allocationsFeeding reads the process's own count, as testing.AllocsPerRun refuses parallel tests.
func allocationsFeeding(screen *pty.Screen, chunk []byte) uint64 {
	screen.Feed(chunk)
	_ = screen.Queries()

	fewest := uint64(math.MaxUint64)

	for range countRounds {
		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)

		for range feedRuns {
			screen.Feed(chunk)
			_ = screen.Queries()
		}

		runtime.ReadMemStats(&after)

		fewest = min(fewest, after.Mallocs-before.Mallocs)
	}

	return fewest
}

func fastestFeedWithin(t *testing.T, chunk []byte, budget time.Duration) time.Duration {
	t.Helper()

	fastest := fastestFeed(t, chunk)
	for range maxTimeAttempts - 1 {
		if fastest <= budget {
			return fastest
		}

		fastest = fastestFeed(t, chunk)
	}

	return fastest
}

func fastestFeed(t *testing.T, chunk []byte) time.Duration {
	t.Helper()

	fastest := time.Duration(1<<63 - 1)

	for range feedRuns {
		screen := filledScreen(t)
		start := time.Now()

		screen.Feed(chunk)

		fastest = min(fastest, time.Since(start))
	}

	return fastest
}

func checkLargestScreen(t *testing.T) {
	t.Helper()

	_, err := pty.NewScreen(pty.Size{Columns: fullColumns, Rows: fullRows})
	if err != nil {
		t.Fatalf("the largest screen is refused: %v", err)
	}

	_, err = pty.NewScreen(pty.Size{Columns: fullColumns, Rows: fullRows + 1})
	if !errors.Is(err, pty.ErrInvalidSize) {
		t.Fatalf("a screen one row larger is not refused: %v", err)
	}

	_, err = pty.NewScreen(pty.Size{Columns: fullColumns + 1, Rows: 1})
	if !errors.Is(err, pty.ErrInvalidSize) {
		t.Fatalf("a screen one column wider is not refused: %v", err)
	}
}

func BenchmarkScreenFeed(b *testing.B) {
	for _, unit := range costUnits() {
		b.Run(unit.name, func(b *testing.B) {
			screen := filledScreen(b)
			chunk := chunkOf(unit.unit)

			b.SetBytes(int64(len(chunk)))
			b.ReportAllocs()

			for b.Loop() {
				screen.Feed(chunk)
			}
		})
	}
}
