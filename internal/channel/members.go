package channel

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/deliver"
	"github.com/kumoSleeping/iridium/internal/store"
)

var (
	ErrNick = errors.New("a nick is letters, digits, _ and -, at most 32")
	// ErrNickTaken: another agent of this Iridium goes by the nick: choose another.
	ErrNickTaken = errors.New("another agent of this Iridium goes by it; choose another")
	// ErrFarNick: another Iridium runs the agent: its nick is chosen there.
	ErrFarNick  = errors.New("another Iridium runs this agent: its nick is set there")
	ErrNoMember = errors.New("no such member")
	ErrMember   = errors.New("already in the channel")
	ErrChannel  = errors.New("no such channel")
)

// written makes channel's default people (everyone) a row of its own, once someone changes its
// members. ErrChannel: channel is none.
func (s *Service) written(channel string) error {
	if _, ok := s.Channel(channel); !ok {
		return ErrChannel
	}
	rows, err := s.st.ChannelMembers(channel)
	if err != nil || len(rows) > 0 {
		return err
	}
	defer s.changed()
	return s.st.PutChannelMember(store.ChannelMember{Channel: channel, Member: Everyone, Triggers: PersonRow})
}

// given is the nick GiveNick gives session, kept, where it has none (tests alone).
func (s *Service) given(session string) error {
	if s.GiveNick == nil || s.Nick(session) != "" {
		return nil
	}
	nick := s.GiveNick(session, s.NickTaken)
	if nick == "" {
		return nil
	}
	defer s.changed()
	return s.st.SetNick(session, nick)
}

// NickTaken: an agent goes by nick (any case).
func (s *Service) NickTaken(nick string) bool {
	for _, n := range s.members().nicks {
		if strings.EqualFold(n, nick) {
			return true
		}
	}
	return false
}

// SetNick makes nick what session's agent is called by, in every channel ("": none, it goes by
// its name). ErrNick: no nick; ErrNickTaken: another agent of this Iridium goes by it (any
// case), or a person or an app does (PersonNamed), the agent is to choose another; ErrFarNick: another Iridium runs it.
func (s *Service) SetNick(session, nick string) error {
	if nick != "" && !deliver.ValidNick(nick) {
		return ErrNick
	}
	if _, far := s.far(session); far {
		return ErrFarNick
	}
	if nick != "" && s.PersonNamed != nil && s.PersonNamed(nick) {
		return personTaken(fmt.Sprintf("nick %q is taken: a person or an app of this Iridium goes by it; choose another", nick))
	}
	defer s.changed()
	if err := s.st.SetNick(session, nick); errors.Is(err, store.ErrNickTaken) {
		return fmt.Errorf("nick %q is taken: %w", nick, ErrNickTaken)
	} else if err != nil {
		return err
	}
	return nil
}

// Join puts session's agent in channel, its subscriptions on (none: only what names it): a
// subscription. There it sees what is said and is called by what names it; it has seen nothing
// of the channel yet. nick, if any, becomes what it is called by; none, it keeps what it has
// (none: its name calls it, docs/channels.md "称呼"). One at a time; a join that fails leaves
// the nick as it was.
func (s *Service) Join(channel, session string, on []api.Trigger, nick string) (Member, error) {
	s.jmu.Lock()
	defer s.jmu.Unlock()
	if s.In(channel, session) {
		return Member{}, ErrMember
	}
	on, err := CleanOn(on, store.AgentMember(session))
	if err != nil {
		return Member{}, err
	}
	if nick != "" && !deliver.ValidNick(nick) {
		return Member{}, ErrNick
	}
	if err := s.written(channel); err != nil {
		return Member{}, err
	}
	was := s.Nick(session)
	if nick != "" {
		if err := s.SetNick(session, nick); err != nil {
			return Member{}, err
		}
	} else if err := s.given(session); err != nil {
		return Member{}, err
	}
	row := store.ChannelMember{Channel: channel, Member: store.AgentMember(session), Triggers: EncodeTriggers(on)}
	err = s.st.PutChannelMember(row)
	s.changed()
	if err != nil {
		if was != s.Nick(session) {
			_ = s.SetNick(session, was)
		}
		return Member{}, err
	}
	return Member{ChannelMember: row, Session: session, Nick: s.Nick(session)}, nil
}

// Moved: session next goes on in session old's place (a session cleared): the channels old is
// a member of, its nick and its face are next's.
func (s *Service) Moved(old, next string) error {
	s.jmu.Lock()
	defer s.jmu.Unlock()
	defer s.changed()
	return s.st.MoveAgent(old, next)
}

// Leave takes member out of channel.
func (s *Service) Leave(channel, member string) error {
	var before []string
	if _, agent := store.SessionOfMember(member); !agent && s.OnPeople != nil {
		before = s.People(channel)
	}
	ok, err := s.st.RemoveChannelMember(channel, member)
	s.changed()
	if err == nil && !ok {
		err = ErrNoMember
	}
	if err == nil && before != nil {
		s.OnPeople(channel, before, s.People(channel))
	}
	return err
}

// Change sets a member's nick (an agent's, in every channel) and an agent's subscriptions (nil:
// as they are).
func (s *Service) Change(channel, member string, nick *string, on *[]api.Trigger) (Member, error) {
	if err := s.written(channel); err != nil {
		return Member{}, err
	}
	ms, err := s.Members(channel)
	if err != nil {
		return Member{}, err
	}
	for _, m := range ms {
		if m.Member != member {
			continue
		}
		if nick != nil {
			if !m.Agent() {
				return Member{}, ErrNick
			}
			if err := s.SetNick(m.Session, *nick); err != nil {
				return Member{}, err
			}
			m.Nick = *nick
		}
		if on != nil {
			if !m.Agent() {
				return Member{}, fmt.Errorf("%w: a person subscribes to nothing", ErrOn)
			}
			set, err := CleanOn(*on, m.Member)
			if err != nil {
				return Member{}, err
			}
			m.Triggers = EncodeTriggers(set)
		}
		defer s.changed()
		return m, s.st.PutChannelMember(m.ChannelMember)
	}
	return Member{}, ErrNoMember
}

// Create makes a channel, listed in cwd at machine. Its people are
// everyone until they are set (the server sets a new one's as it makes it); it has no agent
// until one joins.
func (s *Service) Create(c store.Channel) error {
	if c.ID == "" {
		return ErrChannel
	}
	defer s.changed()
	return s.st.PutChannel(c)
}

// Rename names a channel.
func (s *Service) Rename(id, name string) error {
	c, ok := s.Channel(id)
	if !ok {
		return ErrChannel
	}
	c.Name = name
	defer s.changed()
	return s.st.PutChannel(c)
}

// Remove takes a channel away, its members with it; what was said in it stays.
func (s *Service) Remove(id string) error {
	if _, ok := s.Channel(id); !ok {
		return ErrChannel
	}
	defer s.changed()
	return s.st.DeleteChannel(id)
}

// Seen moves session's read position in its channel up to seq.
func (s *Service) Seen(channel, session string, seq int64) {
	defer s.changed()
	if err := s.st.SetChannelSeen(channel, store.AgentMember(session), seq); err != nil {
		s.logf("channel %s: %s read to %d: %v", channel, session, seq, err)
	}
}

// Unseen moves session's read position in channel back to seq: what it was to be given after
// that never reached it.
func (s *Service) Unseen(channel, session string, seq int64) {
	defer s.changed()
	if err := s.st.RewindChannelSeen(channel, store.AgentMember(session), seq); err != nil {
		s.logf("channel %s: %s back to %d: %v", channel, session, seq, err)
	}
}

// Between are channel's messages with numbers above after and below before, the latest limit
// of them, in order.
func (s *Service) Between(channel string, after, before int64, limit int) ([]Message, error) {
	rows, err := s.st.ChannelMessages(channel, before, -1, limit)
	if err != nil {
		return nil, err
	}
	var out []Message
	for _, r := range rows {
		if r.Seq > after {
			out = append(out, read(r))
		}
	}
	return out, nil
}

// ---- the people ----

// PersonMember is the member a login of an app is; AppMember, all of an app's logins.
func PersonMember(app, login string) string { return app + "/" + login }
func AppMember(app string) string           { return app + "/*" }

// validPeople: m names people: everyone, an app's logins, or one login.
func validPeople(m string) bool {
	if m == Everyone {
		return true
	}
	app, login, ok := strings.Cut(m, "/")
	return ok && app != "" && login != "" && !strings.HasPrefix(m, "agent:") && !strings.ContainsAny(m, " \n")
}

// People are the people of channel as written: Everyone, apps' logins ("<app>/*"), logins
// ("<app>/<login>").
func (s *Service) People(channel string) []string {
	ms, _ := s.Members(channel)
	var out []string
	for _, m := range ms {
		if !m.Agent() {
			out = append(out, m.Member)
		}
	}
	return out
}

// Has: login of app is one of channel's people, so may speak in it, answer its agents and
// change its members. Whoever is not still reads it.
func (s *Service) Has(channel, app, login string) bool {
	for _, m := range s.People(channel) {
		if m == Everyone || m == AppMember(app) || (login != "" && m == PersonMember(app, login)) {
			return true
		}
	}
	return false
}

// SetPeople makes people the people of channel, in place of those it had; none is everyone.
func (s *Service) SetPeople(channel string, people []string) error {
	if len(people) == 0 {
		people = []string{Everyone}
	}
	for _, p := range people {
		if !validPeople(p) {
			return fmt.Errorf("%w: %q", ErrPeople, p)
		}
	}
	if err := s.written(channel); err != nil {
		return err
	}
	// Told after the index is made anew (the defers run last first), and only when it is done.
	before, done := s.People(channel), false
	if s.OnPeople != nil {
		defer func() {
			if done {
				s.OnPeople(channel, before, s.People(channel))
			}
		}()
	}
	defer s.changed()
	for _, old := range before {
		if !slices.Contains(people, old) {
			if _, err := s.st.RemoveChannelMember(channel, old); err != nil {
				return err
			}
		}
	}
	for _, p := range people {
		if slices.Contains(people, Everyone) && p != Everyone {
			continue // everyone: the rest says nothing more
		}
		if err := s.st.PutChannelMember(store.ChannelMember{Channel: channel, Member: p, Triggers: PersonRow}); err != nil {
			return err
		}
	}
	done = true
	return nil
}

// ErrPeople: not a way to name people.
var ErrPeople = errors.New("people: \"*\", \"<app>/*\" or \"<app>/<login>\"")

// personTaken: a nick a person or an app goes by, ErrNickTaken as one an agent goes by is.
type personTaken string

func (e personTaken) Error() string        { return string(e) }
func (e personTaken) Is(target error) bool { return target == ErrNickTaken }
