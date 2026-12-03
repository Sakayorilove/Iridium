package tui

import (
	"fmt"
	"strings"
)

// Screen draws a column of rows at the bottom of the normal screen: what was drawn before and is
// still on the screen is drawn again where it changed; what scrolled off into the scrollback is
// left as it is. It knows where its first row is (Top), so a mouse event's row is one of its
// rows. Autowrap is off while it draws (Begin), so a row it measured wrong is cut, not wrapped.
type Screen struct {
	W, H   int
	rows   []string
	top    int  // the screen row (1-based) of rows[0]; below 1 once it scrolled off
	placed bool // top is known
	cur    cursor
}

// Begin is what turns the terminal to the screen's ways, End what turns it back.
const (
	Begin = "\x1b[?7l\x1b[?2004h"
	End   = "\x1b[?7h\x1b[?2004l\x1b[?25h"
)

// SetTop says where the first row will be drawn (a cursor report's row) before anything is.
func (s *Screen) SetTop(row int) { s.top, s.placed = max(1, row), true }

// Top is the screen row of the first row; Placed, whether it is known yet.
func (s *Screen) Top() int     { return s.top }
func (s *Screen) Placed() bool { return s.placed }

// RowAt is the row drawn at screen row y (1-based), -1 for none.
func (s *Screen) RowAt(y int) int {
	i := y - s.top
	if i < 0 || i >= len(s.rows) {
		return -1
	}
	return i
}

// Visible is the first row still on the screen.
func (s *Screen) Visible() int { return max(0, 1-s.top) }

// Draw draws rows (each at most W cells), the cursor at row crow, column ccol (0-based; crow
// -1 hides it), and gives what to write: only the rows that changed, each written over where it
// is (nothing cleared first, so nothing flickers), new ones under the last, the frame as one
// (synchronized output, where the terminal has it). Nothing changed: "".
type cursor struct{ row, col int }

func (s *Screen) Draw(rows []string, crow, ccol int) string {
	var b strings.Builder
	if !s.placed {
		s.SetTop(s.H)
	}
	vis := s.Visible()
	n := min(len(rows), len(s.rows))
	for i := vis; i < n; i++ {
		if rows[i] != s.rows[i] {
			fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[K", s.top+i, rows[i])
		}
	}
	switch {
	case len(rows) < len(s.rows):
		at := max(len(rows), vis)
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[J", s.top+at)
	case len(rows) > len(s.rows):
		i := len(s.rows)
		if i == 0 {
			fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[K", s.top, rows[0])
			i = 1
		} else {
			fmt.Fprintf(&b, "\x1b[%d;1H", s.top+i-1)
		}
		for ; i < len(rows); i++ {
			b.WriteString("\r\n" + rows[i] + "\x1b[K")
		}
		if last := s.top + len(rows) - 1; last > s.H {
			s.top -= last - s.H
		}
	}
	s.rows = rows
	cur := cursor{-1, 0}
	if crow >= 0 && crow < len(rows) {
		cur = cursor{s.top + crow, ccol + 1}
	}
	if b.Len() == 0 && cur == s.cur {
		return ""
	}
	s.cur = cur
	out := "\x1b[?2026h\x1b[?25l" + b.String()
	if cur.row >= 0 {
		out += fmt.Sprintf("\x1b[%d;%dH\x1b[?25h", cur.row, cur.col)
	}
	return out + "\x1b[?2026l"
}

// Redraw is everything drawn again from the top of a cleared screen and scrollback: after the
// window's size changed (rows measured anew).
func (s *Screen) Redraw(rows []string, crow, ccol int) string {
	s.rows, s.top, s.cur = nil, 1, cursor{}
	return "\x1b[H\x1b[2J\x1b[3J" + s.Draw(rows, crow, ccol)
}

// Leave is the cursor put under the last row, the screen left to the shell.
func (s *Screen) Leave() string {
	if len(s.rows) == 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[%d;1H\r\n", min(s.H, s.top+len(s.rows)-1))
}
