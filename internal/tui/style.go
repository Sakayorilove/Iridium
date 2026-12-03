package tui

import (
	"os"
	"strconv"
	"strings"
	"unicode"
)

// Style is how a span of text is drawn: a few attributes, the accent colour or another of the
// 256 (Fg), a background (Bg).
type Style uint32

const (
	Bold Style = 1 << iota
	Faint
	Italic
	Underline
	Reverse
	Accent // the one colour; without colour, bold
	Code   // inline code: the accent, not bold
)

// Fg is colour n of the 256 for the text, Bg for the background (both 0-255).
func Fg(n int) Style { return Style(n+1) << 8 }
func Bg(n int) Style { return Style(n+1) << 17 }

// fg, bg are the colours st has (n+1), 0 none.
func (st Style) fg() int { return int(st>>8) & 0x1ff }
func (st Style) bg() int { return int(st>>17) & 0x1ff }

// Shade is the background of what stands apart (the input, a person's words): a step from the
// terminal's own, lighter on a dark one, darker on a light one (COLORFGBG says which).
var Shade = func() Style {
	if fgbg := os.Getenv("COLORFGBG"); fgbg != "" {
		parts := strings.Split(fgbg, ";")
		if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil && (n == 7 || n == 15) {
			return Bg(254)
		}
	}
	return Bg(236)
}()

// Color: draw the accent in colour (false under NO_COLOR). Escapes: draw any style at all.
var (
	Color   = true
	Escapes = true
)

// AccentSGR is the accent's colour (a quiet blue); FaintSGR, faint text's grey.
const (
	AccentSGR = "38;5;110"
	FaintSGR  = "38;5;245"
)

// SGR is the escape that sets st (after a reset), "" for none.
func (st Style) SGR() string {
	if !Escapes || st == 0 {
		return ""
	}
	var p []string
	if st&Bold != 0 || (st&Accent != 0 && !Color) {
		p = append(p, "1")
	}
	// Faint: a grey where there is colour (SGR 2 is too faint on many terminals), else dim.
	faintGrey := st&Faint != 0 && Color && st&(Accent|Code) == 0 && st.fg() == 0
	if st&Faint != 0 && !faintGrey {
		p = append(p, "2")
	}
	if st&Italic != 0 {
		p = append(p, "3")
	}
	if st&Underline != 0 {
		p = append(p, "4")
	}
	if st&Reverse != 0 {
		p = append(p, "7")
	}
	switch {
	case !Color:
	case st&(Accent|Code) != 0:
		p = append(p, AccentSGR)
	case st.fg() != 0:
		p = append(p, "38;5;"+strconv.Itoa(st.fg()-1))
	case faintGrey:
		p = append(p, FaintSGR)
	}
	if st.bg() != 0 && Color {
		p = append(p, "48;5;"+strconv.Itoa(st.bg()-1))
	}
	if len(p) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(p, ";") + "m"
}

// Span is text in one style.
type Span struct {
	Text  string
	Style Style
}

// Line is a row's spans.
type Line []Span

// S is a span.
func S(text string, st Style) Span { return Span{text, st} }

// String is the line drawn: its spans with their escapes, reset at the end.
func (l Line) String() string {
	var b strings.Builder
	open := false
	for _, s := range l {
		if s.Text == "" {
			continue
		}
		if sgr := s.Style.SGR(); sgr != "" {
			b.WriteString(sgr)
			open = true
		}
		b.WriteString(s.Text)
		if open {
			b.WriteString("\x1b[0m")
			open = false
		}
	}
	return b.String()
}

// On is the line with st added to each span (a background), padded with it to width cells.
func (l Line) On(st Style, width int) Line {
	out := make(Line, 0, len(l)+1)
	for _, s := range l {
		out = append(out, Span{s.Text, s.Style | st})
	}
	if n := width - l.Width(); n > 0 {
		out = append(out, Span{strings.Repeat(" ", n), st})
	}
	return out
}

// CutTo is the line cut to at most w cells (its last span cut at a character).
func (l Line) CutTo(w int) Line {
	var out Line
	n := 0
	for _, s := range l {
		sw := Width(s.Text)
		if n+sw <= w {
			out = append(out, s)
			n += sw
			continue
		}
		var b strings.Builder
		for _, r := range s.Text {
			if n+RuneWidth(r) > w {
				break
			}
			b.WriteRune(r)
			n += RuneWidth(r)
		}
		return append(out, Span{b.String(), s.Style})
	}
	return out
}

// Width is the line's width in cells.
func (l Line) Width() int {
	n := 0
	for _, s := range l {
		n += Width(s.Text)
	}
	return n
}

// Plain is the line's text.
func (l Line) Plain() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	return b.String()
}

// Wrap breaks spans (a paragraph, no newlines) into lines at most width cells wide: at spaces
// where it can, anywhere in a run of wide characters, inside a word only when the word alone is
// wider than a line. Spaces a break falls on are dropped.
func Wrap(spans Line, width int) []Line {
	if width < 1 {
		width = 1
	}
	type cell struct {
		r  rune
		st Style
		w  int
	}
	var cells []cell
	for _, s := range spans {
		for _, r := range s.Text {
			cells = append(cells, cell{r, s.Style, RuneWidth(r)})
		}
	}
	build := func(cs []cell) Line {
		var l Line
		for _, c := range cs {
			if n := len(l); n > 0 && l[n-1].Style == c.st {
				l[n-1].Text += string(c.r)
			} else {
				l = append(l, Span{string(c.r), c.st})
			}
		}
		return l
	}
	var out []Line
	for len(cells) > 0 {
		w, end := 0, 0
		for end < len(cells) && w+cells[end].w <= width {
			w += cells[end].w
			end++
		}
		if end == len(cells) {
			out = append(out, build(cells))
			break
		}
		if end == 0 {
			end = 1 // a character wider than the line: alone on it
		}
		// Back to a break: after a space, or between characters where either is wide.
		brk := end
		if !unicode.IsSpace(cells[end].r) {
			for brk = end; brk > 0; brk-- {
				a, b := cells[brk-1], cells[brk]
				if unicode.IsSpace(a.r) || a.w == 2 || b.w == 2 {
					break
				}
			}
			if brk == 0 {
				brk = end
			}
		}
		line := cells[:brk]
		for len(line) > 0 && unicode.IsSpace(line[len(line)-1].r) {
			line = line[:len(line)-1]
		}
		out = append(out, build(line))
		cells = cells[brk:]
		for len(cells) > 0 && cells[0].r == ' ' {
			cells = cells[1:]
		}
	}
	if len(out) == 0 {
		out = append(out, nil)
	}
	return out
}
