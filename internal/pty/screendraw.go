package pty

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

func (s *Screen) print(char rune) {
	char = s.mapped(char)

	width := s.width(char)
	if width == 0 {
		return
	}

	if width == wideWidth {
		if s.columns < wideWidth {
			char, width = utf8.RuneError, 1
		}
	}

	s.lastPrinted = char

	if s.cursor.wrapPending {
		s.wrap()
	}

	if width == wideWidth {
		s.makeRoomForWide()
	}

	s.draw(char, width)
	s.advance(width)
}

func (s *Screen) advance(width int) {
	s.cursor.column += width
	if s.cursor.column >= s.columns {
		s.cursor.column = s.columns - 1
		s.cursor.wrapPending = s.autowrap
	}
}

func (s *Screen) wrap() {
	s.cursor.wrapPending = false
	s.cursor.column = 0
	s.lineFeed()
}

func (s *Screen) makeRoomForWide() {
	if s.cursor.column < s.columns-1 {
		return
	}

	if s.autowrap {
		s.wrap()

		return
	}

	s.cursor.column = s.columns - wideWidth
}

func (s *Screen) draw(char rune, width int) {
	row := s.cursorLine()
	column := s.cursor.column

	if s.cursor.concealed {
		for offset := range width {
			s.put(row, column+offset, ' ')
		}

		return
	}

	s.put(row, column, char)

	if width == wideWidth {
		s.put(row, column+1, cellWideTail)
	}
}

func (s *Screen) cursorLine() *line { return &s.shown().rows[s.cursor.row] }

func (s *Screen) put(row *line, column int, char rune) {
	cells := row.cells
	if cells[column] == char {
		return
	}

	if cells[column] == cellWideTail {
		if column > 0 {
			cells[column-1] = cellEmpty
		}
	}

	if column+1 < len(cells) {
		if cells[column+1] == cellWideTail {
			cells[column+1] = cellEmpty
		}
	}

	cells[column] = char
	row.written = true
	s.changed = true
}

func (s *Screen) fill(row *line, start, end int, char rune) {
	if start >= end {
		return
	}

	cells := row.cells
	for column := start; column < end; column++ {
		cells[column] = char
	}

	row.written = true
	s.changed = true
	s.repairAt(cells, start)
	s.repairAt(cells, end)
}

func (s *Screen) repairAt(cells []rune, column int) {
	if column < len(cells) {
		if cells[column] == cellWideTail {
			if !s.wideHead(cells, column-1) {
				cells[column] = cellEmpty
			}
		}
	}

	if !s.wideHead(cells, column-1) {
		return
	}

	if column >= len(cells) {
		cells[column-1] = cellEmpty

		return
	}

	if cells[column] != cellWideTail {
		cells[column-1] = cellEmpty
	}
}

func (s *Screen) wideHead(cells []rune, column int) bool {
	if column < 0 {
		return false
	}

	if column >= len(cells) {
		return false
	}

	if cells[column] == cellWideTail {
		return false
	}

	return s.width(cells[column]) == wideWidth
}

func (s *Screen) width(char rune) int {
	if char < ' ' {
		return 0
	}

	if char < asciiDelete {
		return 1
	}

	if char < c1End {
		return 0
	}

	if char < combiningStart {
		return 1
	}

	if unicode.In(char, unicode.Mn, unicode.Me, unicode.Cf, unicode.Zl, unicode.Zp) {
		return 0
	}

	_, wide := slices.BinarySearchFunc(s.wide, char, compareRange)
	if wide {
		return wideWidth
	}

	return 1
}

func (s *Screen) mapped(char rune) rune {
	graphics := s.cursor.graphicsG0
	if s.cursor.shifted {
		graphics = s.cursor.graphicsG1
	}

	if !graphics {
		return char
	}

	if char < graphicsFirst {
		return char
	}

	if char >= graphicsFirst+graphicsCount {
		return char
	}

	return s.graphics[char-graphicsFirst]
}

func (s *Screen) lineFeed() {
	s.cursor.wrapPending = false

	if s.cursor.row == s.bottom {
		s.scrollUp(1)

		return
	}

	if s.cursor.row < s.rows-1 {
		s.cursor.row++
	}
}

func (s *Screen) reverseIndex() {
	s.cursor.wrapPending = false

	if s.cursor.row == s.top {
		s.scrollDown(1)

		return
	}

	if s.cursor.row > 0 {
		s.cursor.row--
	}
}

func (s *Screen) scrollUp(count int) {
	s.rotateUp(s.shown().rows[s.top:s.bottom+1], count)
}

func (s *Screen) scrollDown(count int) {
	s.rotateDown(s.shown().rows[s.top:s.bottom+1], count)
}

func (s *Screen) rotateUp(rows []line, count int) {
	count = min(count, len(rows))
	if !s.anyWritten(rows) {
		return
	}

	slices.Reverse(rows[:count])
	slices.Reverse(rows[count:])
	slices.Reverse(rows)

	for index := len(rows) - count; index < len(rows); index++ {
		s.clearLine(&rows[index])
	}

	s.changed = true
}

func (s *Screen) rotateDown(rows []line, count int) {
	count = min(count, len(rows))
	if !s.anyWritten(rows) {
		return
	}

	slices.Reverse(rows)
	slices.Reverse(rows[:count])
	slices.Reverse(rows[count:])

	for index := range count {
		s.clearLine(&rows[index])
	}

	s.changed = true
}

func (s *Screen) anyWritten(rows []line) bool {
	for _, row := range rows {
		if row.written {
			return true
		}
	}

	return false
}

func (s *Screen) eraseCells(row *line, start, end int) {
	if !row.written {
		return
	}

	if start >= end {
		return
	}

	clear(row.cells[start:end])

	s.changed = true
	s.repairAt(row.cells, start)
	s.repairAt(row.cells, end)
}

func (s *Screen) clearLine(row *line) {
	if !row.written {
		return
	}

	clear(row.cells)
	row.written = false
	s.changed = true
}

func (s *Screen) clearGrid(cleared *grid) {
	for index := range cleared.rows {
		s.clearLine(&cleared.rows[index])
	}
}
