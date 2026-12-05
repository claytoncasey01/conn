package pty

import "strconv"

// MaxPreambleBytes bounds a mode preamble: every mode written once is 47 bytes.
const MaxPreambleBytes = 64

// MaxReplayBytes bounds a viewer's replay with the default limits.
const MaxReplayBytes = maxScrollbackBytes + MaxPreambleBytes

const (
	modeCursorKeys       = 1
	modeKeypad           = 66
	modeMouseX10         = 9
	modeMouseNormal      = 1000
	modeMouseButton      = 1002
	modeMouseAny         = 1003
	modeMouseSGR         = 1006
	modeMouseSGRPixels   = 1016
	mouseOff             = 0
	defaultMouseEncoding = 0
	escapeByte           = 0x1b
	c1LeadByte           = 0xc2
	decimal              = 10
)

func (s *Screen) inputMode(mode int, set bool) bool {
	switch mode {
	case modeCursorKeys:
		s.cursorKeys = set
	case modeKeypad:
		s.keypad = set
	case modeMouseX10, modeMouseNormal, modeMouseButton, modeMouseAny:
		s.mouseTracking = mouseOff
		if set {
			s.mouseTracking = mode
		}
	case modeMouseSGR, modeMouseSGRPixels:
		s.mouseEncoding = defaultMouseEncoding
		if set {
			s.mouseEncoding = mode
		}
	default:
		return false
	}

	return true
}

func (s *Screen) resetInputModes() {
	s.pasteResets++
	s.cursorKeys = false
	s.keypad = false
	s.bracketedPaste = false
	s.focusReports = false
	s.mouseTracking = mouseOff
	s.mouseEncoding = defaultMouseEncoding
}

// softReset is DECSTR, as xterm.js does it: the modes reset, the mouse kept.
func (s *Screen) softReset() {
	s.pasteResets++
	s.cursorKeys = false
	s.keypad = false
	s.bracketedPaste = false
	s.focusReports = false
	s.origin = false
	s.autowrap = true
	s.top, s.bottom = 0, s.rows-1
}

// ModePreamble puts a reset terminal into the screen's modes, for a replay from windowStart.
func (s *Screen) ModePreamble(windowStart uint64) []byte {
	out := make([]byte, 0, MaxPreambleBytes)

	if s.onAlternate {
		if s.alternateFrom < windowStart {
			out = appendMode(out, modeAlternateSaveCursor)
		}
	}

	if s.cursorKeys {
		out = appendMode(out, modeCursorKeys)
	}

	if s.keypad {
		out = append(out, "\x1b="...)
	}

	if s.bracketedPaste {
		out = appendMode(out, modeBracketedPaste)
	}

	if s.focusReports {
		out = appendMode(out, modeFocusReports)
	}

	if s.mouseTracking != mouseOff {
		out = appendMode(out, s.mouseTracking)
	}

	if s.mouseEncoding != defaultMouseEncoding {
		out = appendMode(out, s.mouseEncoding)
	}

	if len(out) > MaxPreambleBytes {
		panic("pty: a mode preamble is longer than PreambleBytesMax")
	}

	return out
}

func (s *Screen) noteSequenceStart(current byte) {
	switch current {
	case escapeByte, c1LeadByte:
		s.sequenceStart = s.fed
	}
}

func appendMode(out []byte, mode int) []byte {
	out = append(out, "\x1b[?"...)
	out = strconv.AppendInt(out, int64(mode), decimal)

	return append(out, 'h')
}
