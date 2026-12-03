package tui_test

import (
	"reflect"
	"strings"
	"testing"

	. "github.com/kumoSleeping/iridium/internal/tui"
	"github.com/kumoSleeping/iridium/internal/tui/vt"
)

func plain(ls []Line) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Plain())
	}
	return out
}

func TestWidth(t *testing.T) {
	for s, w := range map[string]int{"abc": 3, "你好": 4, "a中b": 4, "é": 1, "é": 1, "👍": 2, "\x1b[1mbold\x1b[0m": 4, "\x1b]52;c;eA==\x07x": 1, "ｱ": 1, "，": 2} {
		if got := Width(s); got != w {
			t.Errorf("Width(%q) = %d, want %d", s, got, w)
		}
	}
	if got := Cut("你好世界", 5); got != "你好…" || Width(got) > 5 {
		t.Errorf("Cut: %q", got)
	}
}

func TestWrap(t *testing.T) {
	got := plain(Wrap(Line{S("the quick brown fox jumps", 0)}, 10))
	if want := []string{"the quick", "brown fox", "jumps"}; !reflect.DeepEqual(got, want) {
		t.Errorf("words: %q", got)
	}
	got = plain(Wrap(Line{S("中文的句子没有空格也能断开", 0)}, 10))
	for _, l := range got {
		if Width(l) > 10 {
			t.Errorf("wide: %q is %d wide", l, Width(l))
		}
	}
	if strings.Join(got, "") != "中文的句子没有空格也能断开" {
		t.Errorf("wide lost words: %q", got)
	}
	got = plain(Wrap(Line{S("abcdefghijklmnop", 0)}, 6))
	if want := []string{"abcdef", "ghijkl", "mnop"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a long word: %q", got)
	}
	// Styles kept across the break.
	ls := Wrap(Line{S("plain ", 0), S("bold words", Bold)}, 11)
	if len(ls) != 2 || ls[1][0].Style != Bold || ls[1][0].Text != "words" {
		t.Errorf("styles: %#v", ls)
	}
}

func TestMarkdown(t *testing.T) {
	md := "# Title\n\nSome **bold** and `code`, a [link](http://x).\n\n- one\n- two words here\n  1. nested\n\n```go\nfunc f() {}\n```\n> quoted\nsnake_case_name stays"
	got := plain(Markdown(md, 12))
	want := []string{"Title", "", "Some bold", "and code, a", "link.", "", "• one", "• two words", "  here", "  1. nested", "", "  func f()", "  {}", "│ quoted", "snake_case_n", "ame stays"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("markdown:\n%q\nwant\n%q", got, want)
	}
	ls := Markdown("a **b** `c` *d*", 40)
	styles := map[string]Style{}
	for _, s := range ls[0] {
		styles[strings.TrimSpace(s.Text)] = s.Style
	}
	if styles["b"] != Bold || styles["c"] != Code || styles["d"] != Italic || styles["a"] != 0 {
		t.Errorf("inline styles: %#v", ls[0])
	}
	if got := plain(Markdown("2*3 = 6, a * b", 40)); got[0] != "2*3 = 6, a * b" {
		t.Errorf("lone stars: %q", got)
	}
}

func TestEditor(t *testing.T) {
	var e Editor
	e.Insert("hello world")
	e.WordLeft()
	if e.Cursor() != 6 {
		t.Errorf("word left: %d", e.Cursor())
	}
	e.KillWord()
	if e.Text() != "world" {
		t.Errorf("kill word: %q", e.Text())
	}
	e.End()
	e.Insert("\n第二行")
	e.Up()
	if e.Cursor() != 3 {
		t.Errorf("up keeps the column: %d", e.Cursor())
	}
	e.Home()
	e.KillEnd()
	if e.Text() != "\n第二行" {
		t.Errorf("kill end: %q", e.Text())
	}
	if s := e.Submit(); s != "\n第二行" || !e.Empty() {
		t.Errorf("submit: %q", s)
	}
	e.Insert("draft")
	if !e.Prev() || e.Text() != "\n第二行" || !e.Next() || e.Text() != "draft" {
		t.Errorf("history: %q", e.Text())
	}

	// Layout: wide characters measured; a full row's end puts the cursor on the next.
	var l Editor
	l.Insert("ab你好cd")
	rows, r, c := l.Layout(S("> ", 0), 8)
	if got := plain(rows); !reflect.DeepEqual(got, []string{"> ab你好", "  cd"}) || r != 1 || c != 4 {
		t.Errorf("layout: %q %d %d", got, r, c)
	}
	l.Set("abcdef")
	if rows, r, c = l.Layout(S("> ", 0), 8); len(rows) != 2 || r != 1 || c != 2 {
		t.Errorf("full row: %q %d %d", plain(rows), r, c)
	}
	if p := l.ColAt(S("> ", 0), 8, 0, 4); p != 2 {
		t.Errorf("ColAt: %d", p)
	}
}

func TestKeys(t *testing.T) {
	var d Decoder
	ks := d.Feed([]byte("a\x1b[D\x1b[1;5C\x1b[3~\r\x1b\r\x7f\x17\x1b[13;2u\x1b[27;2;13~\x1b[<2;10;5M\x1b[<64;1;1M\x1b[5;7R"))
	kinds := []KeyKind{KeyRune, KeyLeft, KeyRight, KeyDelete, KeyEnter, KeyNewline, KeyBackspace, KeyRune, KeyNewline, KeyNewline, KeyMouse, KeyMouse, KeyCursor}
	if len(ks) != len(kinds) {
		t.Fatalf("keys: %+v", ks)
	}
	for i, k := range ks {
		if k.Kind != kinds[i] {
			t.Errorf("key %d: %+v, want kind %d", i, k, kinds[i])
		}
	}
	if !ks[2].Ctrl || !ks[7].Ctrl || ks[7].Rune != 'w' || ks[10].Mouse.Button != 2 || ks[10].Mouse.X != 10 || ks[11].Mouse.Wheel != -1 || ks[12].Row != 5 {
		t.Errorf("details: %+v", ks)
	}
	// A paste in pieces, its end marker split; a lone escape is Esc once flushed; UTF-8 split.
	ks = d.Feed([]byte("\x1b[200~line one\r\nline"))
	ks = append(ks, d.Feed([]byte(" two\x1b[20"))...)
	ks = append(ks, d.Feed([]byte("1~"))...)
	if len(ks) != 1 || ks[0].Kind != KeyPaste || ks[0].Text != "line one\nline two" {
		t.Errorf("paste: %+v", ks)
	}
	if ks = d.Feed([]byte{0x1b}); len(ks) != 0 || !d.Pending() {
		t.Errorf("lone escape: %+v", ks)
	}
	if ks = d.Flush(); len(ks) != 1 || ks[0].Kind != KeyEsc {
		t.Errorf("flushed: %+v", ks)
	}
	b := []byte("你")
	ks = append(d.Feed(b[:1]), d.Feed(b[1:])...)
	if len(ks) != 1 || ks[0].Rune != '你' {
		t.Errorf("split rune: %+v", ks)
	}
}

// The screen draws again only what is on it: a changed row in view, rows added at the end
// (scrolling the first off), and keeps the scrollback as it was.
func TestScreen(t *testing.T) {
	term := vt.New(20, 4)
	var s Screen
	s.W, s.H = 20, 4
	s.SetTop(1)
	draw := func(rows ...string) {
		term.Write([]byte(s.Draw(rows, len(rows)-1, 0)))
	}
	draw("a", "b", "> ")
	if got := term.Screen(); got != "a\nb\n>" {
		t.Errorf("first: %q", got)
	}
	draw("a", "b", "c", "d", "> ")
	if got := term.All(); got != "a\nb\nc\nd\n>" || s.Top() != 0 || s.RowAt(1) != 1 {
		t.Errorf("grown: %q top %d", got, s.Top())
	}
	draw("A", "b", "C", "d", "> x")
	if got := term.All(); got != "a\nb\nC\nd\n> x" {
		t.Errorf("changed: %q", got)
	}
	draw("A", "b", "C", "> x")
	if got := term.Screen(); got != "b\nC\n> x" {
		t.Errorf("shrunk: %q", got)
	}
	term.Write([]byte(s.Redraw([]string{"1", "2"}, 1, 0)))
	if got := term.All(); got != "1\n2" || s.Top() != 1 {
		t.Errorf("redraw: %q", got)
	}
}
