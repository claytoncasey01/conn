package pty

import (
	"fmt"
	"slices"
	"strings"
)

// Screen models what a session's terminal shows, built from the program's output alone.
type Screen struct {
	size           Size
	columns        int
	rows           int
	main           grid
	alternate      grid
	onAlternate    bool
	cursor         cursorState
	top            int
	bottom         int
	autowrap       bool
	origin         bool
	bracketedPaste bool
	focusReports   bool
	cursorKeys     bool
	keypad         bool
	mouseTracking  int
	mouseEncoding  int
	fed            uint64
	sequenceStart  uint64
	alternateFrom  uint64
	pasteResets    uint64
	lastPrinted    rune
	parser         parser
	queries        []Query
	generation     uint64
	changed        bool
	wide           []runeRange
	graphics       [graphicsCount]rune
	answered       []queryRow
}

type grid struct {
	rows  []line
	saved cursorState
}

type line struct {
	cells   []rune
	written bool
}

type cursorState struct {
	row         int
	column      int
	wrapPending bool
	concealed   bool
	graphicsG0  bool
	graphicsG1  bool
	shifted     bool
}

const (
	cellEmpty    rune = 0
	cellWideTail rune = -1
	tabColumns        = 8
)

// NewScreen is a blank screen of size, or ErrInvalidSize for a size the host refuses.
func NewScreen(size Size) (*Screen, error) {
	err := checkSize(size)
	if err != nil {
		return nil, err
	}

	columns, rows := int(size.Columns), int(size.Rows)
	screen := &Screen{
		size: size, columns: columns, rows: rows,
		main: newGrid(columns, rows), alternate: newGrid(columns, rows), onAlternate: false,
		cursor: cursorState{}, top: 0, bottom: rows - 1, autowrap: true, origin: false,
		bracketedPaste: false, focusReports: false, cursorKeys: false, keypad: false,
		mouseTracking: mouseOff, mouseEncoding: defaultMouseEncoding,
		fed: 0, sequenceStart: 0, alternateFrom: 0, pasteResets: 0,
		lastPrinted: cellEmpty, parser: parser{}, queries: make([]Query, 0, maxQueriesPending),
		generation: 0, changed: false,
		wide: wideRanges(), graphics: lineDrawing(), answered: answeredQueries(),
	}

	return screen, nil
}

func checkSize(size Size) error {
	if size.Columns == 0 {
		return fmt.Errorf("%w: no columns", ErrInvalidSize)
	}

	if size.Rows == 0 {
		return fmt.Errorf("%w: no rows", ErrInvalidSize)
	}

	if size.Columns > maxColumns {
		return fmt.Errorf("%w: %d columns, at most %d", ErrInvalidSize, size.Columns, maxColumns)
	}

	if size.Rows > maxRows {
		return fmt.Errorf("%w: %d rows, at most %d", ErrInvalidSize, size.Rows, maxRows)
	}

	cells := int(size.Columns) * int(size.Rows)
	if cells > maxCells {
		return fmt.Errorf("%w: %d cells, at most %d", ErrInvalidSize, cells, maxCells)
	}

	return nil
}

func newGrid(columns, rows int) grid {
	cells := make([]rune, columns*rows)
	lines := make([]line, rows)

	for index := range lines {
		start := index * columns
		lines[index] = line{cells: cells[start : start+columns : start+columns], written: false}
	}

	return grid{rows: lines, saved: cursorState{}}
}

// Lines is the bottom count lines of the screen as text, as `cmux read-screen` gives them.
func (s *Screen) Lines(count int) []string {
	if count <= 0 {
		return []string{}
	}

	shown := s.shown().rows
	first := max(len(shown)-count, 0)
	lines := make([]string, 0, len(shown)-first)

	var builder strings.Builder

	builder.Grow(s.columns)

	for _, row := range shown[first:] {
		lines = append(lines, rowText(&builder, row))
	}

	end := len(lines)
	for end > 0 {
		if lines[end-1] != "" {
			break
		}

		end--
	}

	return lines[:end]
}

func rowText(builder *strings.Builder, row line) string {
	if !row.written {
		return ""
	}

	builder.Reset()

	for _, cell := range row.cells {
		switch cell {
		case cellWideTail:
		case cellEmpty:
			builder.WriteByte(' ')
		default:
			builder.WriteRune(cell)
		}
	}

	return strings.TrimRight(builder.String(), " ")
}

// Cursor is the cursor's row and column, from 0 at the top left.
func (s *Screen) Cursor() (int, int) { return s.cursor.row, s.cursor.column }

// Size is the screen's size.
func (s *Screen) Size() Size { return s.size }

// Generation counts the changes to what the screen shows; equal generations read the same.
func (s *Screen) Generation() uint64 { return s.generation }

// FocusReports is whether the program has asked for focus reports (mode 1004).
func (s *Screen) FocusReports() bool { return s.focusReports }

// PasteResets is how many times the program turned bracketed paste off, or reset.
func (s *Screen) PasteResets() uint64 { return s.pasteResets }

// BracketedPaste is whether the program has asked for pastes bracketed (mode 2004).
func (s *Screen) BracketedPaste() bool { return s.bracketedPaste }

// Queries takes the queries noted since the last call, oldest first.
func (s *Screen) Queries() []Query {
	if len(s.queries) == 0 {
		return nil
	}

	taken := slices.Clone(s.queries)
	s.queries = s.queries[:0]

	return taken
}

// Resize makes the screen size, dropping rows from the top to keep the cursor on its text.
func (s *Screen) Resize(size Size) error {
	err := checkSize(size)
	if err != nil {
		return err
	}

	columns, rows := int(size.Columns), int(size.Rows)
	shift := max(s.cursor.row-(rows-1), 0)

	s.main = s.resized(s.main, columns, rows, shift)
	s.alternate = s.resized(s.alternate, columns, rows, shift)
	s.size, s.columns, s.rows = size, columns, rows
	s.top, s.bottom = 0, rows-1
	s.cursor = s.clamped(s.cursor, shift)
	s.main.saved = s.clamped(s.main.saved, shift)
	s.alternate.saved = s.clamped(s.alternate.saved, shift)
	s.generation++

	return nil
}

func (s *Screen) resized(old grid, columns, rows, shift int) grid {
	fresh := newGrid(columns, rows)
	fresh.saved = old.saved

	for index := range fresh.rows {
		source := index + shift
		if source >= len(old.rows) {
			continue
		}

		row := &fresh.rows[index]
		copy(row.cells, old.rows[source].cells)
		row.written = old.rows[source].written
		s.repairAt(row.cells, columns)
	}

	return fresh
}

func (s *Screen) clamped(cursor cursorState, shift int) cursorState {
	cursor.row = min(max(cursor.row-shift, 0), s.rows-1)
	cursor.column = min(cursor.column, s.columns-1)
	cursor.wrapPending = false

	return cursor
}

func (s *Screen) shown() *grid {
	if s.onAlternate {
		return &s.alternate
	}

	return &s.main
}

func (s *Screen) reset() {
	s.clearGrid(&s.main)
	s.clearGrid(&s.alternate)
	s.main.saved = cursorState{}
	s.alternate.saved = cursorState{}
	s.show(false)
	s.cursor = cursorState{}
	s.top, s.bottom = 0, s.rows-1
	s.autowrap = true
	s.origin = false
	s.resetInputModes()
	s.lastPrinted = cellEmpty
}

// show shows the alternate or main screen; leaving the alternate clears it, as xterm.js does.
func (s *Screen) show(alternate bool) {
	if s.onAlternate == alternate {
		return
	}

	if alternate {
		s.alternateFrom = s.sequenceStart
	}

	if !alternate {
		s.clearGrid(&s.alternate)
	}

	s.onAlternate = alternate
	s.changed = true
}
