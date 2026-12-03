package satori

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Mentions to apps (kumo, 2026-12-02: a Satori bot framework pulled into a channel reacts as on a
// real platform): what the page and the agents write as "@name" (docs/channels.md: a word by
// itself, outside code and quoted lines, the longest name that fits) reaches an app's connection
// as <at id="…" name="…"/>, so that NoneBot's to_me and Koishi's atSelf see it: a login by its
// user id, an agent by its member ("agent:<session>"), 全体成员 as <at type="all"/>, 全体Agent as
// <at role="agent"/>. The page and the host read the words as they are.

// Mention is a name words may call in a channel, and the user it is.
type Mention struct {
	Name string
	ID   string
}

// Namer is a Backend that says the names words may call in session: its agents' nicks, the
// logins that see it.
type Namer interface {
	Named(session string) []Mention
}

// MemberSeer is a Backend that says whether c, an app's login, is one of channel session's
// people (named, or its app named; everyone does not count): an app's message events are of
// those channels alone (kumo, 2026-12-02).
type MemberSeer interface {
	Member(c Caller, session string) bool
}

// namedCache keeps Named's answers a moment: asked for each event of each app's connection.
type namedCache struct {
	mu sync.Mutex
	m  map[string]namedAt
}

type namedAt struct {
	at time.Time
	ms []Mention
}

// named is Named(session), at most a second old; none when the backend says none.
func (s *Service) named(session string) []Mention {
	n, ok := s.b.(Namer)
	if !ok {
		return nil
	}
	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	if v, ok := s.names.m[session]; ok && time.Since(v.at) < time.Second {
		return v.ms
	}
	ms := n.Named(session)
	if s.names.m == nil || len(s.names.m) > 256 {
		s.names.m = map[string]namedAt{}
	}
	s.names.m[session] = namedAt{time.Now(), ms}
	return ms
}

// forApp is content as app reads it in session: the names it calls as <at>, its own logins by
// their own ids (ownIDs); the page's and the host's as they are.
func (s *Service) forApp(app, session, content string) string {
	if person(app) {
		return content
	}
	if strings.Contains(content, "@") {
		content = WithAts(content, s.named(session))
	}
	return strings.ReplaceAll(content, `<at id="`+Escape(app)+`/`, `<at id="`)
}

// ownUser is u as app sees it: its own login "<app>/<login>" by the login's id alone (its
// self_id); anyone else as they are (kumo #270).
func ownUser(app string, u *User) *User {
	if u == nil || person(app) {
		return u
	}
	if id, ok := strings.CutPrefix(u.ID, app+"/"); ok {
		v := *u
		v.ID = id
		return &v
	}
	return u
}

// UserNamer is a Backend that says the name a user (an app's login, "<app>/<login>") goes by
// now: a message's author as the app is renamed.
type UserNamer interface {
	UserName(id string) (string, bool)
}

// WithAts writes each "@name" of content (a message's, its words escaped, elements in it) that
// names one of ms, or 全体成员 / 全体Agent, as an <at> element: a word by itself (not after a
// letter, digit, _, -, @, / or .; ending where no word goes on), outside elements, code (`…`,
// fenced blocks) and quoted lines (> …), the longest name that fits.
func WithAts(content string, ms []Mention) string {
	type name struct {
		low []rune
		el  string
	}
	var names []name
	add := func(n, el string) {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, name{[]rune(strings.ToLower(Escape(n))), el})
		}
	}
	add("全体成员", `<at type="all"/>`)
	add("全体Agent", `<at role="agent"/>`)
	for _, m := range ms {
		add(m.Name, `<at id="`+Escape(m.ID)+`" name="`+Escape(m.Name)+`"/>`)
	}
	slices.SortStableFunc(names, func(a, b name) int { return cmp.Compare(len(b.low), len(a.low)) })
	word := func(r rune) bool { return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	var b strings.Builder
	fenced := false
	lines := strings.SplitAfter(content, "\n")
	for _, line := range lines {
		t := strings.TrimSpace(line)
		// A line that opens or closes a fence, or is in one or quoted: as it is.
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			b.WriteString(line)
			continue
		}
		if fenced || strings.HasPrefix(t, "&gt;") {
			b.WriteString(line)
			continue
		}
		rs := []rune(line)
		low := []rune(strings.ToLower(line))
		if len(low) != len(rs) {
			low = make([]rune, len(rs))
			for i, r := range rs {
				low[i] = unicode.ToLower(r)
			}
		}
		code, tag := false, false
		for i := 0; i < len(rs); i++ {
			r := rs[i]
			switch {
			case tag:
				tag = r != '>'
			case r == '<':
				tag = true
			case r == '`':
				code = !code
			case r == '@' && !code && (i == 0 || !(word(rs[i-1]) || rs[i-1] == '@' || rs[i-1] == '/' || rs[i-1] == '.')):
				for _, n := range names {
					end := i + 1 + len(n.low)
					if end <= len(rs) && slices.Equal(low[i+1:end], n.low) && (end == len(rs) || !word(rs[end])) {
						b.WriteString(n.el)
						i = end - 1
						goto next
					}
				}
			}
			b.WriteRune(r)
		next:
		}
	}
	return b.String()
}

// PeopleChanged tells each app's login that became one of channel's people, or stopped being
// one, guild-member-added or guild-member-removed (kumo, 2026-12-02): the channel's folder group
// its guild, the channel in channel, the login the user. A login is one by its own name or its
// app's ("<app>/*"); everyone ("*") is no one's. The page's and the host's are not told.
func (s *Service) PeopleChanged(ch string, before, after []string) {
	in := func(people []string) map[[2]string]bool {
		out := map[[2]string]bool{}
		for _, p := range people {
			app, login, ok := strings.Cut(p, "/")
			if !ok || person(app) || strings.HasPrefix(p, "agent:") {
				continue
			}
			if login == "*" {
				for _, l := range s.b.Logins(app) {
					out[[2]string{app, l.ID}] = true
				}
				continue
			}
			out[[2]string{app, login}] = true
		}
		return out
	}
	was, now := in(before), in(after)
	if len(was) == 0 && len(now) == 0 {
		return
	}
	ss := s.channelSession(ch)
	tell := func(typ string, k [2]string) {
		name := k[1]
		for _, l := range s.b.Logins(k[0]) {
			if l.ID == k[1] {
				name = l.Name
			}
		}
		u := &User{ID: k[1], Name: name}
		ev := Event{Type: typ, Timestamp: time.Now().UnixMilli(), Channel: s.channelMasked(ss), Guild: s.guildOf(ss), User: u,
			Member: &GuildMember{User: u}}
		s.out.add(entry{at: time.Now(), session: ch, ev: ev, app: k[0], login: k[1]})
	}
	for k := range now {
		if !was[k] {
			tell("guild-member-added", k)
		}
	}
	for k := range was {
		if !now[k] {
			tell("guild-member-removed", k)
		}
	}
}
