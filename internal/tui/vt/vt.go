// Package vt is a small terminal for tests: it takes what a program writes (text, the cursor
// moves, erases and scrolling tui uses) and keeps the screen and the scrollback as text, styles
// dropped.
package vt

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/kumoSleeping/iridium/internal/tui"
)

// Term is a W×H terminal.
type Term struct {
	mu       sync.Mutex
	W, H     int
	cells    [][]rune // 0: the right half of a wide character
	Back     []string // what scrolled off, oldest first
	row, col int      // 0-based
	wrap     bool
	pending  []byte
}

func New(w, h int) *Term {
	t := &Term{W: w, H: h, wrap: true}
	t.cells = make([][]rune, h)
	for i := range t.cells {
		t.cells[i] = blank(w)
	}
	return t
}

func blank(w int) []rune {
	r := make([]rune, w)
	for i := range r {
		r[i] = ' '
	}
	return r
}

// Write takes bytes as a terminal does.
func (t *Term) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := append(t.pending, p...)
	t.pending = nil
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == 0x1b:
			n := t.esc(b[i:])
			if n == 0 {
				t.pending = append([]byte(nil), b[i:]...)
				return len(p), nil
			}
			i += n
		case c == '\r':
			t.col = 0
			i++
		case c == '\n':
			t.down()
			i++
		case c == '\b':
			t.col = max(0, t.col-1)
			i++
		case c < 0x20:
			i++
		default:
			if !utf8.FullRune(b[i:]) {
				t.pending = append([]byte(nil), b[i:]...)
				return len(p), nil
			}
			r, n := utf8.DecodeRune(b[i:])
			t.put(r)
			i += n
		}
	}
	return len(p), nil
}

func (t *Term) down() {
	if t.row == t.H-1 {
		t.Back = append(t.Back, strings.TrimRight(string(clean(t.cells[0])), " "))
		copy(t.cells, t.cells[1:])
		t.cells[t.H-1] = blank(t.W)
		return
	}
	t.row++
}

func (t *Term) put(r rune) {
	w := tui.RuneWidth(r)
	if w == 0 {
		return
	}
	if t.col+w > t.W {
		if !t.wrap {
			t.col = t.W - w
		} else {
			t.col = 0
			t.down()
		}
	}
	t.cells[t.row][t.col] = r
	if w == 2 {
		t.cells[t.row][t.col+1] = 0
	}
	t.col += w
	if t.col >= t.W && !t.wrap {
		t.col = t.W - 1
	}
}

// esc handles an escape sequence: its length, 0 if not whole.
func (t *Term) esc(b []byte) int {
	if len(b) < 2 {
		return 0
	}
	switch b[1] {
	case ']':
		for i := 2; i < len(b); i++ {
			if b[i] == 7 {
				return i + 1
			}
			if b[i] == 0x1b && i+1 < len(b) && b[i+1] == '\\' {
				return i + 2
			}
		}
		return 0
	case '[':
	default:
		return 2
	}
	i := 2
	for i < len(b) && (b[i] < 0x40 || b[i] > 0x7E) {
		i++
	}
	if i >= len(b) {
		return 0
	}
	params, final := string(b[2:i]), b[i]
	priv := strings.HasPrefix(params, "?")
	ps := strings.Split(strings.TrimPrefix(params, "?"), ";")
	num := func(j, def int) int {
		if j >= len(ps) || ps[j] == "" {
			return def
		}
		v, err := strconv.Atoi(ps[j])
		if err != nil {
			return def
		}
		return v
	}
	switch final {
	case 'H', 'f':
		t.row, t.col = min(t.H, max(1, num(0, 1)))-1, min(t.W, max(1, num(1, 1)))-1
	case 'A':
		t.row = max(0, t.row-num(0, 1))
	case 'B':
		t.row = min(t.H-1, t.row+num(0, 1))
	case 'C':
		t.col = min(t.W-1, t.col+num(0, 1))
	case 'D':
		t.col = max(0, t.col-num(0, 1))
	case 'G':
		t.col = min(t.W, max(1, num(0, 1))) - 1
	case 'J':
		switch num(0, 0) {
		case 0:
			for c := t.col; c < t.W; c++ {
				t.cells[t.row][c] = ' '
			}
			for r := t.row + 1; r < t.H; r++ {
				t.cells[r] = blank(t.W)
			}
		case 2:
			for r := range t.cells {
				t.cells[r] = blank(t.W)
			}
		case 3:
			t.Back = nil
		}
	case 'K':
		for c := t.col; c < t.W; c++ {
			t.cells[t.row][c] = ' '
		}
	case 'h', 'l':
		if priv && num(0, 0) == 7 {
			t.wrap = final == 'h'
		}
	}
	return i + 1
}

func clean(rs []rune) []rune {
	out := make([]rune, 0, len(rs))
	for _, r := range rs {
		if r != 0 {
			out = append(out, r)
		}
	}
	return out
}

// Screen is the screen's rows as text, trailing blanks and blank rows at the end dropped.
func (t *Term) Screen() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var rows []string
	for _, r := range t.cells {
		rows = append(rows, strings.TrimRight(string(clean(r)), " "))
	}
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return strings.Join(rows, "\n")
}

// All is the scrollback and the screen.
func (t *Term) All() string {
	s := t.Screen()
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.Back) == 0 {
		return s
	}
	return strings.Join(t.Back, "\n") + "\n" + s
}

// Cursor is where the cursor is (1-based).
func (t *Term) Cursor() (row, col int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.row + 1, t.col + 1
}
