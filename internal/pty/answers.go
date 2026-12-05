package pty

import "fmt"

const (
	maxQueriesPending = 8
	maxAnswersQueued  = 8
	// VT220 with ANSI colour and no extension, so a program uses none.
	deviceAttributesReply = "\x1b[?62;22c"
	backgroundQuery       = "11;?"
	stringTerminator      = "\x1b\\"
)

// QueryKind is a terminal query the host answers.
type QueryKind int

const (
	// QueryDeviceAttributes is primary device attributes (DA1, CSI c).
	QueryDeviceAttributes QueryKind = iota + 1
	// QueryBackground is the background colour (OSC 11 ; ?).
	QueryBackground
)

// Query is one query a program sent.
type Query struct {
	Kind QueryKind
}

// RGB is a colour, 0 to 255 a channel.
type RGB struct {
	Red   uint8
	Green uint8
	Blue  uint8
}

// Answers is what the host's replies vary by; the zero value answers black.
type Answers struct {
	Background RGB
}

type queryRow struct {
	kind      QueryKind
	final     byte
	parameter int
	osc       string
}

// answeredQueries omits the cursor position: its reply can spell a key (ESC [ 1 ; 5 R).
func answeredQueries() []queryRow {
	return []queryRow{
		{kind: QueryDeviceAttributes, final: 'c', parameter: 0, osc: ""},
		{kind: QueryBackground, final: 0, parameter: 0, osc: backgroundQuery},
	}
}

// Reply is the bytes that answer query; a kind outside the table panics.
func Reply(answers Answers, query Query) []byte {
	switch query.Kind {
	case QueryDeviceAttributes:
		return []byte(deviceAttributesReply)
	case QueryBackground:
		colour := answers.Background
		reply := fmt.Sprintf("\x1b]11;rgb:%02x%02x/%02x%02x/%02x%02x"+stringTerminator,
			colour.Red, colour.Red, colour.Green, colour.Green, colour.Blue, colour.Blue)

		return []byte(reply)
	}

	panic(fmt.Sprintf("pty: no reply for query kind %d", query.Kind))
}

func (s *Screen) noteControlQuery(final byte) {
	if s.parser.marker != 0 {
		return
	}

	if s.parser.intermediateCount > 0 {
		return
	}

	if s.parser.parameterCount > 1 {
		return
	}

	if s.parser.subparameters {
		return
	}

	for _, row := range s.answered {
		if row.final != final {
			continue
		}

		if row.parameter == s.parser.parameters[0] {
			s.note(row.kind)
		}
	}
}

func (s *Screen) oscDispatch() {
	if s.parser.oscOverflow {
		return
	}

	text := s.parser.osc[:s.parser.oscCount]

	for _, row := range s.answered {
		if row.osc == "" {
			continue
		}

		if string(text) == row.osc {
			s.note(row.kind)
		}
	}
}

func (s *Screen) note(kind QueryKind) {
	if len(s.queries) == maxQueriesPending {
		return
	}

	s.queries = append(s.queries, Query{Kind: kind})
}
