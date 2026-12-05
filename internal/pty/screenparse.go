package pty

import "unicode/utf8"

const (
	maxParameters     = 16
	maxParameterValue = 65535
	maxIntermediates  = 2
	maxOSCBytes       = 16
	decimalBase       = 10
)

const (
	c1Finals        = "@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_"
	oscOtherByte    = 0xff
	continuationEnd = 0xc0
	leadingFirst    = 0xc2
	leadingLast     = 0xf4
)

const (
	controlBell           = 0x07
	controlBackspace      = 0x08
	controlTab            = 0x09
	controlLineFeed       = 0x0a
	controlVerticalTab    = 0x0b
	controlFormFeed       = 0x0c
	controlCarriageReturn = 0x0d
	controlShiftOut       = 0x0e
	controlShiftIn        = 0x0f
	controlCancel         = 0x18
	controlSubstitute     = 0x1a
	controlEscape         = 0x1b
)

type parseState int

const (
	stateGround parseState = iota
	stateEscape
	stateEscapeIntermediate
	stateCSI
	stateOSC
	stateString
)

type parser struct {
	state              parseState
	utf8               [utf8.UTFMax]byte
	utf8Count          int
	marker             byte
	intermediates      [maxIntermediates]byte
	intermediateCount  int
	parameters         [maxParameters]int
	parameterCount     int
	inSubparameter     bool
	subparameters      bool
	ignoring           bool
	escapeIntermediate byte
	osc                [maxOSCBytes]byte
	oscCount           int
	oscOverflow        bool
}

// Feed reads the program's output; it never fails and never writes anything back.
func (s *Screen) Feed(data []byte) {
	s.changed = false

	for _, current := range data {
		s.noteSequenceStart(current)
		s.decode(current)
		s.fed++
	}

	if s.changed {
		s.generation++
	}
}

func (s *Screen) decode(current byte) {
	if s.parser.utf8Count > 0 {
		if continuation(current) {
			s.continueCharacter(current)

			return
		}

		s.parser.utf8Count = 0
		s.step(utf8.RuneError)
	}

	switch {
	case current < utf8.RuneSelf:
		s.stepASCII(current)
	case leading(current):
		s.parser.utf8[0] = current
		s.parser.utf8Count = 1
	default:
		s.step(utf8.RuneError)
	}
}

// step reads a character beyond ASCII; a C1 control acts as ESC and the byte 0x40 below it.
func (s *Screen) step(char rune) {
	if char < c1End {
		s.stepASCII(controlEscape)
		s.stepASCII(c1Finals[char-utf8.RuneSelf])

		return
	}

	switch s.parser.state {
	case stateGround:
		s.print(char)
	case stateCSI:
		s.parser.ignoring = true
	case stateOSC:
		s.collectOSC(oscOtherByte)
	case stateString:
	case stateEscape, stateEscapeIntermediate:
		s.parser.state = stateGround
	}
}

func (s *Screen) stepASCII(current byte) {
	switch s.parser.state {
	case stateGround:
		s.ground(current)
	case stateEscape:
		s.escape(current)
	case stateEscapeIntermediate:
		s.escapeIntermediate(current)
	case stateCSI:
		s.controlSequence(current)
	case stateOSC:
		s.operatingSystemCommand(current)
	case stateString:
		s.ignoredString(current)
	}
}

func (s *Screen) ground(current byte) {
	switch {
	case current < ' ':
		s.execute(current)
	case current < asciiDelete:
		s.print(rune(current))
	}
}

func (s *Screen) continueCharacter(current byte) {
	s.parser.utf8[s.parser.utf8Count] = current
	s.parser.utf8Count++

	pending := s.parser.utf8[:s.parser.utf8Count]
	if !utf8.FullRune(pending) {
		return
	}

	char, _ := utf8.DecodeRune(pending)
	s.parser.utf8Count = 0
	s.step(char)
}

func continuation(current byte) bool {
	if current < utf8.RuneSelf {
		return false
	}

	return current < continuationEnd
}

func leading(current byte) bool {
	if current < leadingFirst {
		return false
	}

	return current <= leadingLast
}

func (s *Screen) execute(control byte) {
	switch control {
	case controlBackspace:
		s.cursor.wrapPending = false
		s.cursor.column = max(s.cursor.column-1, 0)
	case controlTab:
		s.tabForward(1)
	case controlLineFeed, controlVerticalTab, controlFormFeed:
		s.lineFeed()
	case controlCarriageReturn:
		s.cursor.wrapPending = false
		s.cursor.column = 0
	case controlShiftOut:
		s.cursor.shifted = true
	case controlShiftIn:
		s.cursor.shifted = false
	case controlCancel, controlSubstitute:
		s.parser.state = stateGround
	case controlEscape:
		s.beginEscape()
	}
}

func (s *Screen) beginEscape() {
	s.parser.state = stateEscape
	s.parser.escapeIntermediate = 0
}

func (s *Screen) escape(current byte) {
	switch {
	case current < ' ':
		s.execute(current)
	case current == '[':
		s.beginControlSequence()
	case current == ']':
		s.parser.state = stateOSC
		s.parser.oscCount = 0
		s.parser.oscOverflow = false
	case current == 'P', current == 'X', current == '^', current == '_':
		s.parser.state = stateString
	case current < '0':
		s.parser.escapeIntermediate = current
		s.parser.state = stateEscapeIntermediate
	case current < asciiDelete:
		s.parser.state = stateGround
		s.escapeDispatch(current)
	default:
		s.parser.state = stateGround
	}
}

func (s *Screen) escapeIntermediate(current byte) {
	switch {
	case current < ' ':
		s.execute(current)
	case current < '0':
		s.parser.escapeIntermediate = 0
	case current < asciiDelete:
		s.parser.state = stateGround
		s.designate(s.parser.escapeIntermediate, current)
	default:
		s.parser.state = stateGround
	}
}

func (s *Screen) designate(intermediate, final byte) {
	switch intermediate {
	case '(':
		s.cursor.graphicsG0 = final == '0'
	case ')':
		s.cursor.graphicsG1 = final == '0'
	}
}

func (s *Screen) escapeDispatch(final byte) {
	switch final {
	case '7':
		s.shown().saved = s.cursor
	case '8':
		s.restoreCursor()
	case 'D':
		s.lineFeed()
	case 'E':
		s.cursor.column = 0
		s.lineFeed()
	case 'M':
		s.reverseIndex()
	case 'c':
		s.reset()
	case '=':
		s.keypad = true
	case '>':
		s.keypad = false
	}
}

func (s *Screen) beginControlSequence() {
	s.parser.state = stateCSI
	s.parser.marker = 0
	s.parser.intermediateCount = 0
	s.parser.parameters = [maxParameters]int{}
	s.parser.parameterCount = 0
	s.parser.inSubparameter = false
	s.parser.subparameters = false
	s.parser.ignoring = false
}

func (s *Screen) controlSequence(current byte) {
	switch {
	case current < ' ':
		s.execute(current)
	case current < '0':
		s.collectIntermediate(current)
	case current <= '9':
		s.collectDigit(current)
	case current < '<':
		s.separate(current)
	case current < '@':
		s.collectMarker(current)
	case current < asciiDelete:
		s.parser.state = stateGround
		if !s.parser.ignoring {
			s.controlDispatch(current)
		}
	case current == asciiDelete:
	default:
		s.parser.ignoring = true
	}
}

func (s *Screen) collectIntermediate(current byte) {
	if s.parser.intermediateCount == maxIntermediates {
		s.parser.ignoring = true

		return
	}

	s.parser.intermediates[s.parser.intermediateCount] = current
	s.parser.intermediateCount++
}

func (s *Screen) collectDigit(current byte) {
	if s.parser.intermediateCount > 0 {
		s.parser.ignoring = true

		return
	}

	if s.parser.inSubparameter {
		return
	}

	if s.parser.parameterCount == 0 {
		s.parser.parameterCount = 1
	}

	index := s.parser.parameterCount - 1
	if index >= maxParameters {
		return
	}

	value := s.parser.parameters[index]*decimalBase + int(current-'0')
	s.parser.parameters[index] = min(value, maxParameterValue)
}

func (s *Screen) separate(current byte) {
	if current == ':' {
		s.parser.inSubparameter = true
		s.parser.subparameters = true

		return
	}

	s.nextParameter()
}

func (s *Screen) nextParameter() {
	if s.parser.intermediateCount > 0 {
		s.parser.ignoring = true

		return
	}

	s.parser.inSubparameter = false

	if s.parser.parameterCount == 0 {
		s.parser.parameterCount = 1
	}

	// One past the bound is enough to know there were too many.
	s.parser.parameterCount = min(s.parser.parameterCount+1, maxParameters+1)
}

func (s *Screen) collectMarker(current byte) {
	if s.parser.parameterCount > 0 {
		s.parser.ignoring = true

		return
	}

	if s.parser.intermediateCount > 0 {
		s.parser.ignoring = true

		return
	}

	if s.parser.marker != 0 {
		s.parser.ignoring = true

		return
	}

	s.parser.marker = current
}

func (s *Screen) operatingSystemCommand(current byte) {
	switch current {
	case controlBell:
		s.parser.state = stateGround
		s.oscDispatch()
	case controlEscape:
		s.oscDispatch()
		s.beginEscape()
	case controlCancel, controlSubstitute:
		s.parser.state = stateGround
	default:
		s.collectOSC(current)
	}
}

func (s *Screen) collectOSC(current byte) {
	if s.parser.oscCount == maxOSCBytes {
		s.parser.oscOverflow = true

		return
	}

	s.parser.osc[s.parser.oscCount] = current
	s.parser.oscCount++
}

func (s *Screen) ignoredString(current byte) {
	switch current {
	case controlBell, controlCancel, controlSubstitute:
		s.parser.state = stateGround
	case controlEscape:
		s.beginEscape()
	}
}
