package pty

const (
	eraseToEnd   = 0
	eraseToStart = 1
	eraseAll     = 2
)

func (s *Screen) eraseDisplay(part int) {
	rows := s.shown().rows
	row, column := s.cursor.row, s.cursor.column

	switch part {
	case eraseToEnd:
		s.eraseCells(&rows[row], column, s.columns)

		for index := row + 1; index < len(rows); index++ {
			s.clearLine(&rows[index])
		}
	case eraseToStart:
		for index := range row {
			s.clearLine(&rows[index])
		}

		s.eraseCells(&rows[row], 0, column+1)
	case eraseAll:
		s.clearGrid(s.shown())
	}
}

func (s *Screen) eraseLine(part int) {
	row := s.cursorLine()

	switch part {
	case eraseToEnd:
		s.eraseCells(row, s.cursor.column, s.columns)
	case eraseToStart:
		s.eraseCells(row, 0, s.cursor.column+1)
	case eraseAll:
		s.clearLine(row)
	}
}

func (s *Screen) eraseCharacters(count int) {
	column := s.cursor.column
	s.eraseCells(s.cursorLine(), column, min(column+count, s.columns))
}

func (s *Screen) insertCharacters(count int) {
	row := s.cursorLine()
	if !row.written {
		return
	}

	column := s.cursor.column
	count = min(count, s.columns-column)

	copy(row.cells[column+count:], row.cells[column:])
	clear(row.cells[column : column+count])

	s.changed = true
	s.repairAt(row.cells, column)
	s.repairAt(row.cells, column+count)
	s.repairAt(row.cells, s.columns)
}

func (s *Screen) deleteCharacters(count int) {
	row := s.cursorLine()
	if !row.written {
		return
	}

	column := s.cursor.column
	count = min(count, s.columns-column)

	copy(row.cells[column:], row.cells[column+count:])
	clear(row.cells[s.columns-count:])
	s.changed = true
	s.repairAt(row.cells, column)
	s.repairAt(row.cells, s.columns-count)
}

func (s *Screen) insertLines(count int) {
	if !s.inRegion() {
		return
	}

	s.rotateDown(s.shown().rows[s.cursor.row:s.bottom+1], count)
	s.moveTo(s.cursor.row, 0)
}

func (s *Screen) deleteLines(count int) {
	if !s.inRegion() {
		return
	}

	s.rotateUp(s.shown().rows[s.cursor.row:s.bottom+1], count)
	s.moveTo(s.cursor.row, 0)
}

func (s *Screen) inRegion() bool {
	if s.cursor.row < s.top {
		return false
	}

	return s.cursor.row <= s.bottom
}

func (s *Screen) repeat(count int) {
	char := s.lastPrinted
	if char == cellEmpty {
		return
	}

	width := s.width(char)
	if width == wideWidth {
		if s.columns < wideWidth {
			return
		}
	}

	count = min(count, s.columns/width)

	for count > 0 {
		count = s.fillAhead(char, width, count)
	}
}

func (s *Screen) fillAhead(char rune, width, count int) int {
	if s.cursor.wrapPending {
		s.wrap()
	}

	if width == wideWidth {
		s.makeRoomForWide()
	}

	column := s.cursor.column
	drawn := min(count, (s.columns-column)/width)

	if width == wideWidth {
		s.fillWide(s.cursorLine(), column, drawn, char)
	} else {
		s.fill(s.cursorLine(), column, column+drawn, s.drawnAs(char))
	}

	s.advance(drawn * width)

	if !s.autowrap {
		return 0
	}

	return count - drawn
}

func (s *Screen) drawnAs(char rune) rune {
	if s.cursor.concealed {
		return ' '
	}

	return char
}

func (s *Screen) fillWide(row *line, start, count int, char rune) {
	if s.cursor.concealed {
		s.fill(row, start, start+count*wideWidth, ' ')

		return
	}

	end := start + count*wideWidth
	for column := start; column < end; column += wideWidth {
		row.cells[column] = char
		row.cells[column+1] = cellWideTail
	}

	row.written = true
	s.changed = true
	s.repairAt(row.cells, start)
	s.repairAt(row.cells, end)
}
