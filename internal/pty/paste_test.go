package pty_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/testtime"
)

func pasteSession(t *testing.T, cut int) (*pty.Host, pty.ID, *fakeProcess) {
	t.Helper()

	host, spawner := newFakeHost(t, pty.DefaultLimits())

	sessionID, err := host.Start(t.Context(), testSpec(t))
	if err != nil {
		t.Fatal(err)
	}

	process := spawner.last(t)
	process.feed(t, []byte("\x1b[?2004h"))
	waitBracketed(t, host, sessionID, true)
	process.cutNextWrite(cut)

	return host, sessionID, process
}

func waitBracketed(t *testing.T, host *pty.Host, sessionID pty.ID, want bool) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))
	for time.Now().Before(deadline) {
		_, mark, err := host.ScreenLines(sessionID, 1)
		if err != nil {
			t.Fatal(err)
		}

		if mark.BracketedPaste == want {
			return
		}

		time.Sleep(waitPoll)
	}

	t.Fatalf("the screen never read bracketed paste as %v", want)
}

func TestAPasteCutShortIsClosedAloneAndTheNextInputRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		first   string
		cut     int
		next    string
		refused bool
		program string
	}{
		{
			name: "Enter after a cut paste", first: "\x1b[200~rm -rf build/tmp\r\x1b[201~", cut: 13,
			next: "\r", refused: true, program: "\x1b[200~rm -rf \x1b[201~",
		},
		{
			name: "a key after a cut paste", first: "\x1b[200~abcdef\x1b[201~", cut: 9,
			next: "x", refused: true, program: "\x1b[200~abc\x1b[201~",
		},
		{
			name: "cut inside the end marker", first: "\x1b[200~abc\x1b[201~", cut: 12,
			next: "x", refused: true, program: "\x1b[200~abc\x1b[201~",
		},
		{
			name: "cut inside the start marker", first: "ab\x1b[200~cd\x1b[201~", cut: 4,
			next: "x", refused: true, program: "ab\x1b[200~\x1b[201~",
		},
		{
			name: "cut after the whole paste", first: "\x1b[200~abc\x1b[201~y", cut: 15,
			next: "x", refused: false, program: "\x1b[200~abc\x1b[201~x",
		},
		{
			name: "cut before the paste began", first: "ab\x1b[200~cd\x1b[201~", cut: 2,
			next: "x", refused: false, program: "abx",
		},
		{
			name: "cut keys, no paste", first: "abcdef", cut: 3, next: "x", refused: false,
			program: "abcx",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host, sessionID, process := pasteSession(t, tt.cut)

			err := host.Write(sessionID, []byte(tt.first))
			if !errors.Is(err, pty.ErrInputBlocked) {
				t.Fatalf("a write cut short = %v, want ErrInputBlocked", err)
			}

			err = host.Write(sessionID, []byte(tt.next))
			if tt.refused != errors.Is(err, pty.ErrPasteClosed) {
				t.Fatalf("the next input = %v, refused as a closed paste: want %v", err, tt.refused)
			}

			if got := string(process.writtenSoFar()); got != tt.program {
				t.Fatalf("the program read %q, want %q", got, tt.program)
			}

			err = host.Write(sessionID, []byte("z"))
			if err != nil {
				t.Fatal(err)
			}

			if got := string(process.writtenSoFar()); got != tt.program+"z" {
				t.Fatalf("then the program read %q, want %q", got, tt.program+"z")
			}
		})
	}
}

func TestClosingAPasteCountsAsInput(t *testing.T) {
	t.Parallel()

	host, sessionID, _ := pasteSession(t, 9)

	_ = host.Write(sessionID, []byte("\x1b[200~abcdef\x1b[201~"))

	_, before, err := host.ScreenLines(sessionID, 1)
	if err != nil {
		t.Fatal(err)
	}

	_ = host.Write(sessionID, []byte("x"))

	_, after, err := host.ScreenLines(sessionID, 1)
	if err != nil {
		t.Fatal(err)
	}

	if after.Inputs != before.Inputs+1 {
		t.Fatalf("inputs went from %d to %d, want one more for the close", before.Inputs,
			after.Inputs)
	}
}

func TestWriteIfStillRefusesWhileAPasteIsOpen(t *testing.T) {
	t.Parallel()

	host, sessionID, process := pasteSession(t, 9)

	_ = host.Write(sessionID, []byte("\x1b[200~rm -rf build\r\x1b[201~"))
	written := string(process.writtenSoFar())

	time.Sleep(testtime.Scaled(400 * time.Millisecond))

	_, mark, err := host.ScreenLines(sessionID, readScreenLines)
	if err != nil {
		t.Fatal(err)
	}

	if !mark.Quiet {
		t.Fatal("the screen read never settled")
	}

	always := func([]string) bool { return true }

	_, err = host.WriteIfStill(sessionID, mark, readScreenLines, always, []byte("1\r"))
	if !errors.Is(err, pty.ErrPasteOpen) {
		t.Fatalf("a reply while a paste is open = %v, want ErrPasteOpen", err)
	}

	if !errors.Is(err, pty.ErrOtherInput) {
		t.Fatalf("ErrPasteOpen = %v, want it to be ErrOtherInput too", err)
	}

	if got := string(process.writtenSoFar()); got != written {
		t.Fatalf("the program read %q, want only %q", got, written)
	}
}

func TestAnswersAndFocusReportsAreHeldBackInsideAPaste(t *testing.T) {
	t.Parallel()

	host, sessionID, process := pasteSession(t, 9)

	process.feed(t, []byte("\x1b[?1004h"))
	waitFocusReportsAsked(t, host, sessionID)

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	_ = host.Write(sessionID, []byte("\x1b[200~abcdef\x1b[201~"))

	process.feed(t, []byte("\x1b[c"))

	for host.AnswersHeldBack(sessionID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the answer was never held back")
		}

		time.Sleep(waitPoll)
	}

	err := host.Write(sessionID, []byte("\x1b[I"))
	if err != nil {
		t.Fatalf("a focus report while a paste is open = %v", err)
	}

	if got := host.AnswersHeldBack(sessionID); got != 1 {
		t.Fatalf("answers held back = %d after a focus report, want 1: a focus report is not one",
			got)
	}

	if got := string(process.writtenSoFar()); got != "\x1b[200~abc" {
		t.Fatalf("the program read %q, want only the cut paste", got)
	}

	err = host.Write(sessionID, []byte("x"))
	if !errors.Is(err, pty.ErrPasteClosed) {
		t.Fatalf("the next input = %v, want ErrPasteClosed", err)
	}

	process.feed(t, []byte("\x1b[c"))

	for !bytes.Contains(process.writtenSoFar(), []byte("\x1b[?62;22c")) {
		if time.Now().After(deadline) {
			t.Fatal("the answer after the close was never written")
		}

		time.Sleep(waitPoll)
	}
}

func TestAPasteIsNotClosedForAProgramThatStoppedBracketing(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, output string }{
		{"bracketed paste turned off", "\x1b[?2004l"},
		{"turned off, then on again (an exit to a shell)", "\x1b[?2004l\x1b[?2004h"},
		{"a full reset, then on again", "\x1bc\x1b[?2004h"},
		{"a full reset", "\x1bc"},
		{"a soft reset", "\x1b[!p"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host, sessionID, process := pasteSession(t, 9)

			_ = host.Write(sessionID, []byte("\x1b[200~abcdef\x1b[201~"))

			process.feed(t, []byte(tt.output))
			waitPasteResets(t, host, sessionID)

			err := host.Write(sessionID, []byte("x"))
			if err != nil {
				t.Fatal(err)
			}

			if got := string(process.writtenSoFar()); got != "\x1b[200~abcx" {
				t.Fatalf("the program read %q, want no end marker", got)
			}
		})
	}
}

func waitPasteResets(t *testing.T, host *pty.Host, sessionID pty.ID) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))
	for host.PasteResets(sessionID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the screen never read bracketed paste turned off")
		}

		time.Sleep(waitPoll)
	}
}

func TestACloseCutShortIsFinishedNotRepeated(t *testing.T) {
	t.Parallel()

	host, sessionID, process := pasteSession(t, 9)

	_ = host.Write(sessionID, []byte("\x1b[200~abcdef\x1b[201~"))

	process.cutNextWrite(3)

	err := host.Write(sessionID, []byte("x"))
	if !errors.Is(err, pty.ErrInputBlocked) {
		t.Fatalf("a key whose close was cut = %v, want ErrInputBlocked", err)
	}

	err = host.Write(sessionID, []byte("y"))
	if !errors.Is(err, pty.ErrPasteClosed) {
		t.Fatalf("the key after = %v, want ErrPasteClosed", err)
	}

	err = host.Write(sessionID, []byte("z"))
	if err != nil {
		t.Fatal(err)
	}

	const want = "\x1b[200~abc\x1b[201~z"
	if got := string(process.writtenSoFar()); got != want {
		t.Fatalf("the program read %q, want %q", got, want)
	}
}

func TestAResetBeforeThePasteDoesNotKeepItOpen(t *testing.T) {
	t.Parallel()

	host, sessionID, process := pasteSession(t, 0)
	process.feed(t, []byte("\x1b[?2004l\x1b[?2004h"))
	waitPasteResets(t, host, sessionID)
	waitBracketed(t, host, sessionID, true)
	process.cutNextWrite(9)

	_ = host.Write(sessionID, []byte("\x1b[200~abcdef\x1b[201~"))

	err := host.Write(sessionID, []byte("x"))
	if !errors.Is(err, pty.ErrPasteClosed) {
		t.Fatalf("the next input = %v, want ErrPasteClosed", err)
	}

	if got := string(process.writtenSoFar()); got != "\x1b[200~abc\x1b[201~" {
		t.Fatalf("the program read %q", got)
	}
}

func TestAResetWhileThePasteIsBeingWrittenIsSeen(t *testing.T) {
	t.Parallel()

	host, sessionID, process := pasteSession(t, 9)

	process.mu.Lock()
	process.duringCut = func() {
		process.feed(t, []byte("\x1b[?2004l\x1b[?2004h"))
		waitPasteResets(t, host, sessionID)
		waitBracketed(t, host, sessionID, true)
	}
	process.mu.Unlock()

	_ = host.Write(sessionID, []byte("\x1b[200~abcdef\x1b[201~"))

	err := host.Write(sessionID, []byte("x"))
	if err != nil {
		t.Fatalf("the next key = %v, want it typed", err)
	}

	if got := string(process.writtenSoFar()); got != "\x1b[200~abcx" {
		t.Fatalf("the program read %q, want no end marker", got)
	}
}

func waitFocusReportsAsked(t *testing.T, host *pty.Host, sessionID pty.ID) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))
	for time.Now().Before(deadline) {
		_, mark, err := host.ScreenLines(sessionID, 1)
		if err != nil {
			t.Fatal(err)
		}

		if mark.FocusReports {
			return
		}

		time.Sleep(waitPoll)
	}

	t.Fatal("the screen never read focus reports asked for")
}
