package tui

import (
	"strings"
	"unicode"
)

// Editor is the input line: its text, the cursor, and what was sent before (history).
type Editor struct {
	buf     []rune
	pos     int
	history []string
	hi      int    // the entry shown: len(history) is the draft
	draft   string // what was typed before going up the history
}

func (e *Editor) Text() string    { return string(e.buf) }
func (e *Editor) Empty() bool     { return len(e.buf) == 0 }
func (e *Editor) Cursor() int     { return e.pos }
func (e *Editor) SetCursor(p int) { e.pos = max(0, min(p, len(e.buf))) }

// Set replaces the text, the cursor at its end.
func (e *Editor) Set(s string) {
	e.buf = []rune(s)
	e.pos = len(e.buf)
}

// Insert puts s at the cursor.
func (e *Editor) Insert(s string) {
	rs := []rune(s)
	e.buf = append(e.buf[:e.pos], append(rs, e.buf[e.pos:]...)...)
	e.pos += len(rs)
}

// Submit takes the text out (kept in the history, once) and empties the line.
func (e *Editor) Submit() string {
	s := string(e.buf)
	if strings.TrimSpace(s) != "" && (len(e.history) == 0 || e.history[len(e.history)-1] != s) {
		e.history = append(e.history, s)
	}
	e.buf, e.pos, e.hi, e.draft = nil, 0, len(e.history), ""
	return s
}

func (e *Editor) Left()  { e.pos = max(0, e.pos-1) }
func (e *Editor) Right() { e.pos = min(len(e.buf), e.pos+1) }

func word(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// WordLeft moves to the start of the word before the cursor.
func (e *Editor) WordLeft() {
	for e.pos > 0 && !word(e.buf[e.pos-1]) {
		e.pos--
	}
	for e.pos > 0 && word(e.buf[e.pos-1]) {
		e.pos--
	}
}

// WordRight moves past the end of the word after the cursor.
func (e *Editor) WordRight() {
	for e.pos < len(e.buf) && !word(e.buf[e.pos]) {
		e.pos++
	}
	for e.pos < len(e.buf) && word(e.buf[e.pos]) {
		e.pos++
	}
}

// lineStart and lineEnd are where the cursor's line (of the text's own lines) begins and ends.
func (e *Editor) lineStart() int {
	i := e.pos
	for i > 0 && e.buf[i-1] != '\n' {
		i--
	}
	return i
}

func (e *Editor) lineEnd() int {
	i := e.pos
	for i < len(e.buf) && e.buf[i] != '\n' {
		i++
	}
	return i
}

func (e *Editor) Home() { e.pos = e.lineStart() }
func (e *Editor) End()  { e.pos = e.lineEnd() }

func (e *Editor) Backspace() {
	if e.pos > 0 {
		e.buf = append(e.buf[:e.pos-1], e.buf[e.pos:]...)
		e.pos--
	}
}

func (e *Editor) Delete() {
	if e.pos < len(e.buf) {
		e.buf = append(e.buf[:e.pos], e.buf[e.pos+1:]...)
	}
}

func (e *Editor) cut(from, to int) {
	e.buf = append(e.buf[:from], e.buf[to:]...)
	e.pos = from
}

// KillWord takes out the word before the cursor (Ctrl+W, Alt+Backspace).
func (e *Editor) KillWord() {
	end := e.pos
	e.WordLeft()
	e.cut(e.pos, end)
}

// KillStart takes out the line before the cursor (Ctrl+U); KillEnd, after it (Ctrl+K).
func (e *Editor) KillStart() { e.cut(e.lineStart(), e.pos) }
func (e *Editor) KillEnd()   { end := e.lineEnd(); e.buf = append(e.buf[:e.pos], e.buf[end:]...) }

// Up moves to the line above in the text, at the same column; false on the first line.
func (e *Editor) Up() bool {
	s := e.lineStart()
	if s == 0 {
		return false
	}
	col := e.pos - s
	e.pos = s - 1
	e.pos = min(e.lineStart()+col, e.pos)
	return true
}

// Down moves to the line below; false on the last line.
func (e *Editor) Down() bool {
	end := e.lineEnd()
	if end == len(e.buf) {
		return false
	}
	col := e.pos - e.lineStart()
	e.pos = end + 1
	e.pos = min(e.pos+col, e.lineEnd())
	return true
}

// Prev shows the entry before in the history (the draft kept); false at its start.
func (e *Editor) Prev() bool {
	if e.hi == 0 || len(e.history) == 0 {
		return false
	}
	if e.hi > len(e.history) {
		e.hi = len(e.history)
	}
	if e.hi == len(e.history) {
		e.draft = string(e.buf)
	}
	e.hi--
	e.Set(e.history[e.hi])
	return true
}

// Next shows the entry after, the draft after the last; false past it.
func (e *Editor) Next() bool {
	if e.hi >= len(e.history) {
		return false
	}
	e.hi++
	if e.hi == len(e.history) {
		e.Set(e.draft)
	} else {
		e.Set(e.history[e.hi])
	}
	return true
}

// Layout is the text drawn in rows at most width cells wide, the first after prompt, the rest
// after as many spaces; and the cursor's row and column (0-based) among them. Rows break at the
// text's newlines and wherever a row is full; a cursor at the end of a full row is on the next.
func (e *Editor) Layout(prompt Span, width int) (rows []Line, row, col int) {
	pw := Width(prompt.Text)
	width = max(width, pw+2)
	cur := Line{prompt}
	w := pw
	place := func() { row, col = len(rows), w }
	for i, r := range e.buf {
		if i == e.pos {
			place()
		}
		if r == '\n' {
			rows = append(rows, cur)
			cur, w = Line{S(strings.Repeat(" ", pw), 0)}, pw
			continue
		}
		rw := RuneWidth(r)
		if w+rw > width {
			rows = append(rows, cur)
			cur, w = Line{S(strings.Repeat(" ", pw), 0)}, pw
			if i == e.pos {
				place()
			}
		}
		cur = append(cur, S(string(r), 0))
		w += rw
	}
	if e.pos == len(e.buf) {
		place()
		if w >= width {
			rows = append(rows, cur)
			cur, w = Line{S(strings.Repeat(" ", pw), 0)}, pw
			row, col = len(rows), pw
		}
	}
	rows = append(rows, merge(cur))
	for i := range rows {
		rows[i] = merge(rows[i])
	}
	return rows, row, col
}

// ColAt is the place in the text of a cell (row, col) of Layout's rows: a click.
func (e *Editor) ColAt(prompt Span, width, row, col int) int {
	saved := e.pos
	defer func() { e.pos = saved }()
	best := len(e.buf)
	for p := 0; p <= len(e.buf); p++ {
		e.pos = p
		_, r, c := e.Layout(prompt, width)
		if r == row && c <= col {
			best = p
		}
		if r > row {
			if best == len(e.buf) {
				best = max(0, p-1)
			}
			break
		}
	}
	return best
}

// merge joins a line's spans of one style.
func merge(l Line) Line {
	var out Line
	for _, s := range l {
		if n := len(out); n > 0 && out[n-1].Style == s.Style {
			out[n-1].Text += s.Text
			continue
		}
		out = append(out, s)
	}
	return out
}
