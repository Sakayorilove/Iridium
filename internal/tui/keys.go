package tui

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// KeyKind is what a key is.
type KeyKind int

const (
	KeyRune KeyKind = iota // Rune, maybe with Ctrl or Alt
	KeyEnter
	KeyNewline // Shift+Enter, Alt+Enter, Ctrl+J: a new line in the input
	KeyTab
	KeyBackTab
	KeyBackspace
	KeyDelete
	KeyEsc
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyPaste  // Text, as it was pasted (bracketed paste)
	KeyMouse  // Mouse
	KeyCursor // a cursor position report: Row, Col (1-based)
)

// Key is one key pressed, a paste, a mouse event or a report.
type Key struct {
	Kind      KeyKind
	Rune      rune
	Ctrl, Alt bool
	Shift     bool
	Text      string
	Mouse     Mouse
	Row, Col  int
}

// Mouse is a mouse event (SGR 1006): X, Y the cell (1-based); Button 0 left, 1 middle, 2 right;
// Wheel -1 up, 1 down; Release: the button let go; Motion: moved with it held.
type Mouse struct {
	X, Y    int
	Button  int
	Wheel   int
	Release bool
	Motion  bool
}

// Decoder reads keys from the bytes a terminal sends.
type Decoder struct {
	buf   []byte
	paste *strings.Builder
}

const pasteEnd = "\x1b[201~"

var arrows = map[byte]KeyKind{'A': KeyUp, 'B': KeyDown, 'C': KeyRight, 'D': KeyLeft, 'H': KeyHome, 'F': KeyEnd}

// Feed takes bytes as they came: the keys they complete. A lone escape at the end waits for what
// may follow it; Flush takes it as Esc.
func (d *Decoder) Feed(b []byte) []Key {
	d.buf = append(d.buf, b...)
	var out []Key
	for len(d.buf) > 0 {
		if d.paste != nil {
			s := string(d.buf)
			if i := strings.Index(s, pasteEnd); i >= 0 {
				d.paste.WriteString(s[:i])
				out = append(out, Key{Kind: KeyPaste, Text: cleanPaste(d.paste.String())})
				d.paste = nil
				d.buf = d.buf[i+len(pasteEnd):]
				continue
			}
			// Keep what may be the start of the end marker.
			keep := 0
			for k := min(len(s), len(pasteEnd)-1); k > 0; k-- {
				if strings.HasSuffix(s, pasteEnd[:k]) {
					keep = k
					break
				}
			}
			d.paste.WriteString(s[:len(s)-keep])
			d.buf = d.buf[len(s)-keep:]
			return out
		}
		k, n := d.one(d.buf)
		if n == 0 {
			return out // incomplete
		}
		d.buf = d.buf[n:]
		if k != nil {
			out = append(out, *k)
		}
	}
	return out
}

// Pending: bytes are held that may begin a sequence (Flush after a short wait).
func (d *Decoder) Pending() bool { return len(d.buf) > 0 && d.paste == nil }

// Flush takes what is held as it is: a lone escape is Esc; an escape and a key, that key with Alt.
func (d *Decoder) Flush() []Key {
	if d.paste != nil || len(d.buf) == 0 {
		return nil
	}
	b := d.buf
	d.buf = nil
	if b[0] == 0x1b {
		if len(b) == 1 {
			return []Key{{Kind: KeyEsc}}
		}
		ks := d.Feed(b[1:])
		if len(ks) > 0 {
			ks[0].Alt = true
		}
		return ks
	}
	return d.Feed(b)
}

func cleanPaste(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// one reads the key b begins with: it and how many bytes it took (0: not whole yet; nil key:
// nothing to report).
func (d *Decoder) one(b []byte) (*Key, int) {
	c := b[0]
	switch {
	case c == 0x1b:
		if len(b) == 1 {
			return nil, 0
		}
		switch b[1] {
		case '[':
			return d.csi(b)
		case 'O':
			if len(b) < 3 {
				return nil, 0
			}
			k, ok := arrows[b[2]]
			if !ok {
				return nil, 3
			}
			return &Key{Kind: k}, 3
		case '\r', '\n':
			return &Key{Kind: KeyNewline}, 2
		case 0x7f, 0x08:
			return &Key{Kind: KeyBackspace, Alt: true}, 2
		case 0x1b:
			return &Key{Kind: KeyEsc}, 1
		}
		k, n := d.one(b[1:])
		if n == 0 {
			return nil, 0
		}
		if k != nil {
			k.Alt = true
		}
		return k, n + 1
	case c == '\r':
		return &Key{Kind: KeyEnter}, 1
	case c == '\n':
		return &Key{Kind: KeyNewline}, 1
	case c == '\t':
		return &Key{Kind: KeyTab}, 1
	case c == 0x7f || c == 0x08:
		return &Key{Kind: KeyBackspace}, 1
	case c == 0:
		return &Key{Kind: KeyRune, Rune: ' ', Ctrl: true}, 1
	case c < 0x20:
		return &Key{Kind: KeyRune, Rune: rune('a' + c - 1), Ctrl: true}, 1
	}
	if !utf8.FullRune(b) {
		return nil, 0
	}
	r, n := utf8.DecodeRune(b)
	return &Key{Kind: KeyRune, Rune: r}, n
}

// csi reads a CSI sequence: arrows and the keys of the keypad with their modifiers, a mouse
// event, a cursor report, a paste's start, and the keys modifyOtherKeys and kitty's protocol
// send (Shift+Enter).
func (d *Decoder) csi(b []byte) (*Key, int) {
	i := 2
	for i < len(b) && (b[i] < 0x40 || b[i] > 0x7E) {
		i++
	}
	if i >= len(b) {
		if len(b) > 64 {
			return nil, len(b) // not a sequence after all
		}
		return nil, 0
	}
	n := i + 1
	params, final := string(b[2:i]), b[i]
	if strings.HasPrefix(params, "<") && (final == 'M' || final == 'm') {
		return mouse(params[1:], final == 'm'), n
	}
	ps := strings.Split(params, ";")
	num := func(j int) int {
		if j >= len(ps) {
			return 0
		}
		v, _ := strconv.Atoi(ps[j])
		return v
	}
	mods := func(k *Key, m int) *Key {
		if m > 1 {
			m--
			k.Shift, k.Alt, k.Ctrl = m&1 != 0, m&2 != 0, m&4 != 0
		}
		return k
	}
	switch final {
	case 'A', 'B', 'C', 'D', 'H', 'F':
		return mods(&Key{Kind: arrows[final]}, num(1)), n
	case 'Z':
		return &Key{Kind: KeyBackTab}, n
	case 'R':
		return &Key{Kind: KeyCursor, Row: num(0), Col: num(1)}, n
	case 'u': // kitty: code;mods u
		return mods(codeKey(num(0)), num(1)), n
	case '~':
		switch num(0) {
		case 200:
			d.paste = &strings.Builder{}
			return nil, n
		case 27: // modifyOtherKeys: 27;mods;code ~
			return mods(codeKey(num(2)), num(1)), n
		case 1, 7:
			return mods(&Key{Kind: KeyHome}, num(1)), n
		case 4, 8:
			return mods(&Key{Kind: KeyEnd}, num(1)), n
		case 3:
			return mods(&Key{Kind: KeyDelete}, num(1)), n
		case 5:
			return &Key{Kind: KeyPgUp}, n
		case 6:
			return &Key{Kind: KeyPgDn}, n
		}
	}
	return nil, n
}

// codeKey is the key of a code point as kitty and modifyOtherKeys send it: Enter with any
// modifier is a new line.
func codeKey(code int) *Key {
	switch code {
	case 13:
		return &Key{Kind: KeyNewline}
	case 27:
		return &Key{Kind: KeyEsc}
	case 9:
		return &Key{Kind: KeyTab}
	case 127, 8:
		return &Key{Kind: KeyBackspace}
	}
	return &Key{Kind: KeyRune, Rune: rune(code)}
}

func mouse(params string, release bool) *Key {
	ps := strings.Split(params, ";")
	if len(ps) != 3 {
		return nil
	}
	b, _ := strconv.Atoi(ps[0])
	x, _ := strconv.Atoi(ps[1])
	y, _ := strconv.Atoi(ps[2])
	m := Mouse{X: x, Y: y, Button: b & 3, Release: release, Motion: b&32 != 0}
	if b&64 != 0 {
		m.Wheel = -1
		if b&1 != 0 {
			m.Wheel = 1
		}
		m.Button = -1
	}
	return &Key{Kind: KeyMouse, Mouse: m, Shift: b&4 != 0, Alt: b&8 != 0, Ctrl: b&16 != 0}
}
