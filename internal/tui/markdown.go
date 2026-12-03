package tui

import (
	"strings"
	"unicode"
)

// Markdown is md drawn in lines at most width cells wide: headings bold, **bold**, *italic*,
// `code` in the accent, code blocks faint and indented, lists with a bullet and a hanging
// indent, quotes faint behind a bar, links as their words. Blank lines between blocks stay, one.
func Markdown(md string, width int) []Line {
	var out []Line
	blank := func() {
		if n := len(out); n > 0 && len(out[n-1]) > 0 {
			out = append(out, nil)
		}
	}
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	fence := ""
	for _, raw := range lines {
		raw = strings.ReplaceAll(raw, "\t", "    ")
		trim := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(trim, fence) {
				fence = ""
				continue
			}
			for _, l := range Wrap(Line{S(raw, Faint)}, width-2) {
				out = append(out, append(Line{S("  ", 0)}, l...))
			}
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fence = trim[:3]
			continue
		}
		if trim == "" {
			blank()
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		switch {
		case strings.HasPrefix(trim, "#"):
			h := strings.TrimLeft(trim, "#")
			if h == "" || h[0] == ' ' {
				out = append(out, Wrap(inline(strings.TrimSpace(h), Bold), width)...)
				continue
			}
		case trim == "---" || trim == "***" || trim == "___":
			out = append(out, Line{S(strings.Repeat("─", min(width, 24)), Faint)})
			continue
		case strings.HasPrefix(trim, ">"):
			q := strings.TrimSpace(strings.TrimPrefix(trim, ">"))
			for _, l := range Wrap(inline(q, Faint), width-2) {
				out = append(out, append(Line{S("│ ", Faint)}, l...))
			}
			continue
		}
		if mark, rest, ok := listItem(trim); ok {
			pad := strings.Repeat(" ", min(indent, 8))
			lead := pad + mark + " "
			w := Width(lead)
			for i, l := range Wrap(inline(rest, 0), width-w) {
				head := Span{lead, Faint}
				if i > 0 {
					head = Span{strings.Repeat(" ", w), 0}
				}
				out = append(out, append(Line{head}, l...))
			}
			continue
		}
		out = append(out, Wrap(inline(trim, 0), width)...)
	}
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	return out
}

// listItem: a list item's mark as drawn ("•", "3.") and its words.
func listItem(s string) (mark, rest string, ok bool) {
	if len(s) >= 2 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && s[1] == ' ' {
		rest = strings.TrimSpace(s[2:])
		if strings.HasPrefix(rest, "[ ] ") || strings.HasPrefix(rest, "[x] ") {
			return map[bool]string{true: "☑", false: "☐"}[rest[1] == 'x'], rest[4:], true
		}
		return "•", rest, true
	}
	i := 0
	for i < len(s) && i < 4 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && (s[i] == '.' || s[i] == ')') && s[i+1] == ' ' {
		return s[:i+1], strings.TrimSpace(s[i+2:]), true
	}
	return "", "", false
}

// inline is a line's words with their marks read: **bold**, *italic*, `code`, [words](link),
// ~~struck~~ (drawn plain), each on top of base.
func inline(s string, base Style) Line {
	var out Line
	add := func(t string, st Style) {
		if t == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Style == st {
			out[n-1].Text += t
			return
		}
		out = append(out, Span{t, st})
	}
	rs := []rune(s)
	st := base
	var b strings.Builder
	flush := func() { add(b.String(), st); b.Reset() }
	wordy := func(i int) bool { return i >= 0 && i < len(rs) && (unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i])) }
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\\' && i+1 < len(rs) && strings.ContainsRune("\\`*_[]()#>~|", rs[i+1]):
			b.WriteRune(rs[i+1])
			i++
		case r == '`':
			n := 1
			for i+n < len(rs) && rs[i+n] == '`' {
				n++
			}
			tick := strings.Repeat("`", n)
			if end := strings.Index(string(rs[i+n:]), tick); end >= 0 {
				flush()
				code := []rune(string(rs[i+n:])[:end])
				add(strings.TrimSpace(string(code)), base|Code)
				i += n + len(code) + n - 1
				continue
			}
			b.WriteString(tick)
			i += n - 1
		case (r == '*' || r == '_' || r == '~') && i+1 < len(rs) && rs[i+1] == r:
			if r == '_' && (wordy(i-1) || wordy(i+2) && wordy(i-1)) {
				b.WriteRune(r)
				continue
			}
			if r != '~' && st&Bold == 0 && !strings.Contains(string(rs[i+2:]), string([]rune{r, r})) {
				b.WriteString(string([]rune{r, r}))
				i++
				continue
			}
			flush()
			if r != '~' {
				st ^= Bold
			}
			i++
		case (r == '*' || r == '_') && emphasis(rs, i, st&Italic != 0, wordy):
			flush()
			st ^= Italic
		case r == '[':
			close := strings.Index(string(rs[i:]), "](")
			if close > 0 {
				text := []rune(string(rs[i:])[1:close])
				rest := rs[i+len([]rune(string(rs[i:])[:close]))+2:]
				if end := strings.IndexRune(string(rest), ')'); end >= 0 {
					flush()
					add(string(text), st|Underline)
					i += len([]rune(string(rs[i:])[:close])) + 2 + len([]rune(string(rest)[:end]))
					continue
				}
			}
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return out
}

// emphasis: rs[i], a * or _, opens (closing false) or closes italic there: one that opens is
// followed by a word and closed later; one that closes follows a word; an underscore inside a
// word is a letter of it (snake_case).
func emphasis(rs []rune, i int, closing bool, wordy func(int) bool) bool {
	r := rs[i]
	if closing {
		return i > 0 && rs[i-1] != ' ' && (r != '_' || !wordy(i+1))
	}
	if r == '_' && wordy(i-1) || i+1 >= len(rs) || rs[i+1] == ' ' {
		return false
	}
	for j := i + 2; j < len(rs); j++ {
		if rs[j] == r && rs[j-1] != ' ' {
			return true
		}
	}
	return false
}
