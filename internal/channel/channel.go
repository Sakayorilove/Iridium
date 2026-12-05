// Package channel is the channels (docs/channels.md): where people and agents talk. A channel
// keeps what was said in it, a message a number, and who is in it (members.go); an agent's own
// record (its thinking, its tool calls) stays the agent's. What a person said is written as it is
// sent (Say); what an agent writes in a turn a channel's message called is written there as it
// writes it (Begin, BeginWork: docs/route.md), and nowhere else.
package channel

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/kumoSleeping/iridium/internal/activity"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/cron"
	"github.com/kumoSleeping/iridium/internal/deliver"
	"github.com/kumoSleeping/iridium/internal/store"
	"github.com/kumoSleeping/iridium/internal/transcript"
)

// Kinds of message.
const (
	KindUser  = "user"  // a person's words
	KindSaid  = "said"  // an agent's words: of a turn a call woke, or sent with ir (Data.Sent)
	KindAsk   = "ask"   // an agent asks: a question, an approval, a plan
	KindError = "error" // an agent's process ended badly
	KindNote  = "note"  // Iridium's own line: who joined, a message not passed on
	// KindWork: an agent at work that has said nothing yet in its turn: no words, its Data.Work
	// alone (docs/next/ui.md). Agents are not given it; a page draws it as a line.
	KindWork = "work"
)

// PersonRow is what a person member's row keeps where an agent's keeps its subscriptions.
const PersonRow = "all"

// EveryoneOn is the subscription an agent of its own channel has by default where nobody chose
// one (the sessions from before 2026-11-23): the words of every person wake it.
var EveryoneOn = []api.Trigger{{Message: &api.MessageTrigger{From: []string{Everyone}}}}

// TriggersOf are the subscriptions a member's row keeps (docs/channels.md "订阅事件"): an
// agent's, what wakes it beside what names it; a person's (PersonRow), every person's words.
func TriggersOf(raw string) []api.Trigger {
	if raw == PersonRow {
		return slices.Clone(EveryoneOn)
	}
	var on []api.Trigger
	if json.Unmarshal([]byte(raw), &on) != nil || on == nil {
		return []api.Trigger{}
	}
	return on
}

// EncodeTriggers is on as a row keeps it.
func EncodeTriggers(on []api.Trigger) string {
	if on == nil {
		on = []api.Trigger{}
	}
	b, _ := json.Marshal(on)
	return string(b)
}

// ErrOn: a subscription is none there may be.
var ErrOn = errors.New("on")

// errFrom: an entry of a message subscription's from is none of the senders there are.
var errFrom = errors.New("from")

// cleanFrom checks set's entries and drops those twice; self (an agent's own member) may not be
// one, nor may the agents' "agent:*".
func cleanFrom(set []string, self string) ([]string, error) {
	out := []string{}
	for _, e := range set {
		e = strings.TrimSpace(e)
		ok := e == Everyone
		if id, isAgent := strings.CutPrefix(e, "agent:"); isAgent {
			ok = id != "" && id != "*" && e != self
		} else if app, login, cut := strings.Cut(e, "/"); cut {
			ok = app != "" && login != "" && !strings.Contains(login, "/")
		}
		if !ok {
			return nil, errFrom
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

// TextMax is the most an event's Text may be, in characters.
const TextMax = 2000

// CleanOn checks the subscriptions of self (an agent's member, a script's: what it may not
// subscribe to of its own; "" none), each of one kind: Message (from as cleanFrom, words
// trimmed and each once), Command (a name), Cron (as cron reads it), Event (of api.Events).
// The kinds from before them (recv, script, on, people) are taken as theirs now (wake, join).
func CleanOn(on []api.Trigger, self string) ([]api.Trigger, error) {
	out := make([]api.Trigger, 0, len(on))
	for i, t := range on {
		at := func(f string, a ...any) error {
			return fmt.Errorf("%w[%d].%s", ErrOn, i, fmt.Sprintf(f, a...))
		}
		kinds := 0
		if t.Message != nil {
			kinds++
			from, err := cleanFrom(t.Message.From, self)
			if err != nil {
				return nil, at(`message.from: a list of "*" (every person), "<app>/*", "<app>/<login>", "agent:<session>", not its own`)
			}
			var words []string
			for _, w := range t.Message.Words {
				if w = strings.TrimSpace(w); w != "" && !slices.Contains(words, w) {
					words = append(words, w)
				}
			}
			t.Message = &api.MessageTrigger{Words: words}
			if len(from) > 0 {
				t.Message.From = from
			}
		}
		if t.Command != "" {
			kinds++
			t.Command = strings.TrimPrefix(strings.TrimSpace(t.Command), "/")
			if !deliver.ValidNick(t.Command) {
				return nil, at("command: a name, letters, digits, _ and -")
			}
		}
		if t.Cron != "" {
			kinds++
			t.Cron = strings.Join(strings.Fields(t.Cron), " ")
			if _, err := cron.Parse(t.Cron); err != nil {
				return nil, at("cron: %v", err)
			}
		}
		if len(t.Event) > 0 {
			kinds++
			var evs []string
			for _, e := range t.Event {
				e = eventKind(e)
				if !slices.Contains(api.Events, e) {
					return nil, at("event %q: of %s", e, strings.Join(api.Events, " "))
				}
				if !slices.Contains(evs, e) {
					evs = append(evs, e)
				}
			}
			t.Event = evs
		}
		if kinds != 1 {
			return nil, at("each one of message, command, cron, event")
		}
		t.Text = strings.TrimSpace(t.Text)
		if utf8.RuneCountInString(t.Text) > TextMax {
			return nil, at("text: at most %d characters", TextMax)
		}
		out = append(out, t)
	}
	return out, nil
}

// eventKind is an event entry's name as a client gives it: those of before them as theirs now,
// "recv", "script" and "on" (2026-11-23) are "wake", "people" "join" (what is kept has the
// names of now: store migration 64).
func eventKind(e string) string {
	switch e = strings.TrimSpace(e); e {
	case "recv", "script", "on":
		return "wake"
	case "people":
		return "join"
	}
	return e
}

// Everyone is the member that is every login of every app: a channel nobody chose the people
// of has it, and whoever sees the channel may speak in it.
const Everyone = "*"

// Sessions is what the channels ask of the sessions (session.Manager).
type Sessions interface {
	State(id string) (*api.SessionState, error)
	Messages(id string, before, after int64) (api.MessagePage, error)
	Full(id, at string) (string, error)
}

// Data is a message's own, by its kind.
type Data struct {
	// Session: the agent's session the message is from (its files are that session's); Block,
	// its place in that record (messages from before docs/route.md).
	Session string        `json:"session,omitempty"`
	Block   string        `json:"block,omitempty"`
	Files   []api.FileRef `json:"files,omitempty"`
	// From, To: for what an agent said (in its turn, or with ir), the stretch of its own record
	// (Session's) that led to it: the lines it spans. From nil: not known where it began (0 is a
	// place: a session called first, its record empty then).
	From *int64 `json:"from,omitempty"`
	To   int64  `json:"to,omitempty"`
	// Final: the last thing the agent said in its turn.
	Final bool `json:"final,omitempty"`
	// Sent: an agent's words said with ir, not in its turn: given to whom they name as they were
	// sent, not once more as said.
	Sent bool `json:"sent,omitempty"`
	// Quote: the message it answers.
	Quote int64 `json:"quote,omitempty"`
	// Card: an ask's card id.
	Card string `json:"card,omitempty"`
	// Answer: an ask's, once a person answered it: who and what (kumo, 2026-11-27: each said by
	// whom, in the conversation). None: open still, or over unanswered.
	Answer *Answer `json:"answer,omitempty"`
	// Asked: an ask's, what it asked, kept past its close (the ask itself goes with it): drawn
	// as a line in the conversation once answered or over.
	Asked *Asked `json:"asked,omitempty"`
	// Event: what a line of Iridium's own tells of (a member joined, left…), for a page to say
	// in its own words; the message's text says it too.
	Event *Event `json:"event,omitempty"`
	// Activity: what the agent did between the last thing it said and this.
	Activity *activity.Activity `json:"activity,omitempty"`
	// Device: the device a person's browser sent it from (api.Device), for the badge on its
	// avatar; "" not known.
	Device string `json:"device,omitempty"`
	// Script: the script of the channel's IR that said it (its author "script:<name>").
	Script string `json:"script,omitempty"`
	// Writing: the agent is writing it now: its text is what there is so far (docs/next/ui.md).
	Writing bool `json:"writing,omitempty"`
	// Work: what the agent did after saying it (or, of a KindWork, before it said anything),
	// counted live.
	Work *Work `json:"work,omitempty"`
	// Far: an agent's words of another Iridium, carried here live by its app's login before
	// 0.2.108 (the mirrors, docs/link.md): drawn as an agent's are, not as a person's bubble.
	// Nothing makes one now.
	Far bool `json:"far,omitempty"`
	// Edited: when its sender last changed its words once it was said (ms; Amend).
	Edited int64 `json:"edited,omitempty"`
}

// Answer is how an ask was answered: By, the member who did (a login's id), Name as it was
// then; Option, the option's id (allow, deny, always…; "" for words alone); Label, what was
// chosen in words, as its key said it; At (ms).
type Answer struct {
	By     string `json:"by,omitempty"`
	Name   string `json:"name,omitempty"`
	Option string `json:"option,omitempty"`
	Label  string `json:"label,omitempty"`
	At     int64  `json:"at"`
}

// Asked is what an ask asked: its kind (permission, plan, question, manual), its tool, its
// card's first line under the title (a command, a path, a reason, a question).
type Asked struct {
	Kind    string `json:"kind,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// Work is what an agent does after a message of its turn, as the message carries it: Steps
// calls so far, Tool the last one's name, Running while its turn goes on and it has not spoken
// again; At when the first began (ms), Ms how long they took once done. From, To: the lines of
// the agent's own record (Data.Session's) they span, To 0 while running.
type Work struct {
	Steps   int    `json:"steps,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Running bool   `json:"running,omitempty"`
	At      int64  `json:"at,omitempty"`
	Ms      int64  `json:"ms,omitempty"`
	From    int64  `json:"from,omitempty"`
	To      int64  `json:"to,omitempty"`
	// Agents: how many of the steps sent a subagent off (the harness's own: Claude's Agent tool).
	Agents int `json:"agents,omitempty"`
}

// Event is something that happened to a channel, kept as a line of it. Type: "join" (an agent
// joined: Member, Nick, Name), "leave" (Member, Nick), "rename" (Member, Nick its new one, From
// its old), "on" (Member, Nick, On: its subscriptions now; "recv" before them, Recv its receive set), "people" (Added, Removed: member strings; Everyone:
// now everyone), "undelivered" (Seq not given to Nick), "stopped" (Seq not passed on: too many
// agents in a row), "silent" (Member, Nick was called for Seq and said nothing in the channel;
// Reason: why, when its turn ended in an error: 余额不足, an API's words…), "recall" (Seq was
// taken back by Member: recall.go). By: who did it, by name.
type Event struct {
	Type     string        `json:"type"`
	Member   string        `json:"member,omitempty"`
	Nick     string        `json:"nick,omitempty"`
	Name     string        `json:"name,omitempty"`
	From     string        `json:"from,omitempty"`
	Recv     []string      `json:"recv,omitempty"`
	On       []api.Trigger `json:"on,omitempty"`
	Added    []string      `json:"added,omitempty"`
	Removed  []string      `json:"removed,omitempty"`
	Everyone bool          `json:"everyone,omitempty"`
	Seq      int64         `json:"seq,omitempty"`
	// Count: for "stopped", how many turns in a row it came to (Reason "idle": of words alone).
	Count  int    `json:"count,omitempty"`
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"`
	// What: for "profile" (a card changed: Member's, or the channel's when there is none), the
	// fields that did: "name", "avatar".
	What []string `json:"what,omitempty"`
}

// Message is a channel's message with its data read.
type Message struct {
	store.ChannelMessage
	D Data
}

func read(m store.ChannelMessage) Message {
	out := Message{ChannelMessage: m}
	if m.Data != "" {
		_ = json.Unmarshal([]byte(m.Data), &out.D)
	}
	return out
}

func (d Data) encode() string {
	if d.Session == "" && d.Block == "" && d.From == nil && d.To == 0 && len(d.Files) == 0 && !d.Final && !d.Sent && d.Quote == 0 && d.Card == "" && d.Activity == nil && d.Event == nil && d.Script == "" && !d.Writing && d.Work == nil && d.Edited == 0 && !d.Far {
		return ""
	}
	b, _ := json.Marshal(d)
	return string(b)
}

// Member is a member of a channel. Session: the agent's session, if it is one; Nick, what that
// agent is called by, in every channel.
type Member struct {
	store.ChannelMember
	Session string
	Nick    string
}

func (m Member) Agent() bool { return m.Session != "" }

// On are an agent member's subscriptions.
func (m Member) On() []api.Trigger { return TriggersOf(m.Triggers) }

type Service struct {
	st   *store.Store
	ss   Sessions
	logf func(string, ...any)

	// OnRecall, if set, is told a channel before a message of it is taken back (Recall): who
	// keeps which channels have such must know before the store does, or one asking between
	// is told there is none.
	// spoken: the channels a person is known to have spoken in (Spoken): once so, kept.
	spoken   sync.Map
	OnRecall func(channel string)
	// OnPeople, if set, is told channel's people as they were and as they are, after SetPeople
	// changed them.
	OnPeople func(channel string, before, after []string)

	// Numbered: a nick given by default is the harness's name and a number (claude2), as the
	// tests read them; else its name and four hex digits of its session (Claude-b134).
	Numbered bool

	mu    sync.Mutex
	locks map[string]*sync.Mutex // a channel's message is changed by one at a time

	jmu sync.Mutex // one agent joins at a time (Join)

	// rmu: a message taken back (Recall) whole, its time stamped and written, and the giving of a
	// channel's messages to an agent stamped with what was taken back looked at then (Given), one
	// at a time. recalling: tests, told in Recall as it holds rmu.
	rmu       sync.RWMutex
	recalling func()

	// The members as written, all of them, read once and again after a change (members.go).
	imu   sync.Mutex
	index *index

	added      atomic.Pointer[func(Message)] // OnAdded
	listNotify atomic.Pointer[func(Message)] // OnList
}

// OnList has f told whenever a channel's visible message text is created or updated (words
// promoted from KindWork, finalized by Wrote, settled by Revise, or edited) so the sidebar's
// last-message preview stays current.
func (s *Service) OnList(f func(Message)) { s.listNotify.Store(&f) }

func (s *Service) notifyList(m Message) {
	if f := s.listNotify.Load(); f != nil {
		(*f)(m)
	}
}

// OnAdded has f told each message as it is added to a channel (not one said a second time).
// It is called where the message is written, maybe under a session's lock: it must not wait.
func (s *Service) OnAdded(f func(Message)) { s.added.Store(&f) }

// index is every membership written: a channel's rows, the channels each session is in beside
// its own, the agents' nicks, and the channels that are no session's.
type index struct {
	rows  map[string][]store.ChannelMember
	in    map[string][]string
	nicks map[string]string
	own   map[string]store.Channel
}

func (s *Service) members() *index {
	s.imu.Lock()
	defer s.imu.Unlock()
	if s.index != nil {
		return s.index
	}
	ix := &index{rows: map[string][]store.ChannelMember{}, in: map[string][]string{}, nicks: map[string]string{}, own: map[string]store.Channel{}}
	all, err := s.st.AllChannelMembers()
	if err != nil {
		s.logf("channel: the members: %v", err)
		return ix
	}
	for _, r := range all {
		ix.rows[r.Channel] = append(ix.rows[r.Channel], r)
		if id, ok := store.SessionOfMember(r.Member); ok && id != r.Channel {
			ix.in[id] = append(ix.in[id], r.Channel)
		}
	}
	if ix.nicks, err = s.st.Nicks(); err != nil {
		s.logf("channel: the nicks: %v", err)
		ix.nicks = map[string]string{}
		return ix
	}
	chs, err := s.st.Channels()
	if err != nil {
		s.logf("channel: the channels: %v", err)
		return ix
	}
	for _, c := range chs {
		ix.own[c.ID] = c
	}
	s.index = ix
	return ix
}

// Subscribers are the agents of every channel that have subscriptions of their own, as written
// (a channel nobody changed the members of keeps its own agent's default: words alone).
func (s *Service) Subscribers() []Member {
	ix := s.members()
	var out []Member
	for _, rows := range ix.rows {
		for _, r := range rows {
			id, ok := store.SessionOfMember(r.Member)
			if !ok || r.Triggers == "" || r.Triggers == "[]" {
				continue
			}
			out = append(out, Member{ChannelMember: r, Session: id, Nick: ix.nicks[id]})
		}
	}
	return out
}

// changed: the members were written; read them again.
func (s *Service) changed() {
	s.imu.Lock()
	s.index = nil
	s.imu.Unlock()
}

func New(st *store.Store, ss Sessions, logf func(string, ...any)) *Service {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Service{st: st, ss: ss, logf: logf, locks: map[string]*sync.Mutex{}}
}

func (s *Service) lock(ch string) func() {
	s.mu.Lock()
	l := s.locks[ch]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[ch] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// Own is channel id, if it is one of its own (no session's).
func (s *Service) Own(id string) (store.Channel, bool) {
	c, ok := s.members().own[id]
	return c, ok
}

// Owns are the channels of their own, oldest first.
func (s *Service) Owns() []store.Channel {
	ix := s.members()
	out := make([]store.Channel, 0, len(ix.own))
	for _, c := range ix.own {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b store.Channel) int {
		return cmp.Or(cmp.Compare(a.Created, b.Created), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// In are the channels session is in beside its own, in the order it joined them.
func (s *Service) In(session string) []string { return s.members().in[session] }

// Speaks: session's agent is one of channel's: the channel is its own, or it is in it.
func (s *Service) Speaks(channel, session string) bool {
	if session == "" {
		return false
	}
	if channel == session {
		_, own := s.Own(channel)
		return !own
	}
	return slices.Contains(s.In(session), channel)
}

// Spoken: a person has said something in channel (a message of kind user is there). A session
// started for another channel, in whose own nobody spoke, has only its agent's words there, each
// said where it was called: not a place anyone talks in (docs/relay.md).
func (s *Service) Spoken(channel string) bool {
	if _, ok := s.spoken.Load(channel); ok {
		return true
	}
	if !s.st.ChannelHasKind(channel, KindUser) {
		return false
	}
	s.spoken.Store(channel, true)
	return true
}

// Nick is what session's agent is called by; "" if it has none yet (it is in no channel with
// another agent).
func (s *Service) Nick(session string) string { return s.members().nicks[session] }

// Members are channel's members. One nobody has changed has the default: everyone, and (a
// session's) the session it is, which receives everything and speaks in it directly.
func (s *Service) Members(channel string) ([]Member, error) {
	ix := s.members()
	rows := ix.rows[channel]
	if len(rows) == 0 {
		rows = []store.ChannelMember{{Channel: channel, Member: Everyone, Triggers: PersonRow}}
		if _, own := ix.own[channel]; !own {
			rows = append(rows, store.ChannelMember{Channel: channel, Member: store.AgentMember(channel), Triggers: EncodeTriggers(EveryoneOn)})
		}
	}
	out := make([]Member, len(rows))
	for i, r := range rows {
		out[i] = Member{ChannelMember: r}
		if id, ok := store.SessionOfMember(r.Member); ok {
			out[i].Session, out[i].Nick = id, ix.nicks[id]
		}
	}
	return out, nil
}

// Agents are the sessions of channel's agents, in the order they joined.
func (s *Service) Agents(channel string) []string {
	ms, _ := s.Members(channel)
	var out []string
	for _, m := range ms {
		if m.Agent() {
			out = append(out, m.Session)
		}
	}
	return out
}

// Say appends m, a message said now, to its channel. One with a Ref the channel has is not said
// twice.
func (s *Service) Say(m Message) (Message, bool, error) {
	if m.Channel == "" {
		return Message{}, false, errors.New("channel: a message of no channel")
	}
	return s.add(m)
}

func (s *Service) add(m Message) (Message, bool, error) {
	m.Data = m.D.encode()
	if m.At == 0 {
		m.At = time.Now().UnixMilli()
	}
	seq, added, err := s.st.AddChannelMessage(m.ChannelMessage)
	if err != nil {
		return Message{}, false, err
	}
	if !added {
		old, _, err := s.st.ChannelMessage(m.Channel, seq)
		return read(old), false, err
	}
	m.Seq = seq
	if f := s.added.Load(); f != nil {
		(*f)(m)
	}
	return m, true, nil
}

// Doing is what session's agent has done since it last spoke, as its record has it: the tool
// calls after the last words it wrote (activity.Activity), the first one's time First.
func (s *Service) Doing(session string) activity.Activity {
	var did activity.Activity
	p, err := s.ss.Messages(session, -1, -1)
	if err != nil {
		return did
	}
	var calls []api.Block
	for i := len(p.Blocks) - 1; i >= 0; i-- {
		b := p.Blocks[i]
		if b.Kind == api.BlockKindAssistant && strings.TrimSpace(b.Text) != "" || b.Kind == api.BlockKindUser {
			break
		}
		if b.Kind == api.BlockKindTool {
			calls = append(calls, b)
		}
	}
	for i := len(calls) - 1; i >= 0; i-- {
		b := calls[i]
		did.Add(activity.Call{Name: b.Name, Input: s.input(session, b), Failed: b.Result != nil && b.Result.Error, At: b.Time})
	}
	return did
}

// input is a tool call's whole input.
func (s *Service) input(session string, b api.Block) string {
	if b.Length > len([]rune(b.Input)) {
		if full, err := s.ss.Full(session, b.At); err == nil {
			return full
		}
	}
	return b.Input
}

// Given: text is what an agent was given of a channel (assemble.ChannelTurn or ChannelOverhear):
// the words under their number with the channel's context, or an overheard live message.
func Given(text string) bool {
	return (strings.HasPrefix(text, "#") && strings.Contains(text, "\n<channel-context")) ||
		strings.HasPrefix(text, "<channel-overhear>")
}

// Final marks message seq as the last its agent said in the turn.
func (s *Service) Final(m Message) Message {
	if m.D.Final || m.Seq == 0 {
		return m
	}
	m.D.Final = true
	// Read again: it may have been found in the record meanwhile.
	if cur, ok, err := s.st.ChannelMessage(m.Channel, m.Seq); err == nil && ok {
		c := read(cur)
		c.D.Final = true
		m = c
	}
	if err := s.st.SetChannelMessageData(m.Channel, m.Seq, m.D.encode()); err != nil {
		s.logf("channel %s: marking %d: %v", m.Channel, m.Seq, err)
	}
	return m
}

// List is a page of channel's messages (store.ChannelMessages).
func (s *Service) List(channel string, before, after int64, limit int) ([]Message, error) {
	rows, err := s.st.ChannelMessages(channel, before, after, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Message, len(rows))
	for i, r := range rows {
		out[i] = read(r)
	}
	return out, nil
}

// Latest is channel's last message that someone said (a person's, an agent's; not Iridium's own
// lines), if any.
func (s *Service) Latest(channel string) (Message, bool) {
	rows, err := s.st.ChannelMessages(channel, 0, -1, 20)
	if err != nil {
		return Message{}, false
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if m := read(rows[i]); m.Kind == KindUser || m.Kind == KindSaid {
			return m, true
		}
	}
	return Message{}, false
}

// Search are channel's messages that have all of words, the latest limit of them, in order.
func (s *Service) Search(channel, words string, limit int) ([]Message, error) {
	rows, err := s.st.SearchChannelMessages(channel, words, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Message, len(rows))
	for i, r := range rows {
		out[i] = read(r)
	}
	return out, nil
}

// Get is message seq of channel.
func (s *Service) Get(channel string, seq int64) (Message, bool) {
	m, ok, err := s.st.ChannelMessage(channel, seq)
	if err != nil || !ok || m.Gone {
		return Message{}, false
	}
	return read(m), true
}

// ByRef is the message of channel that is from ref (an input's id, an ask's card).
func (s *Service) ByRef(channel, ref string) (Message, bool) {
	m, ok, err := s.st.ChannelMessageByRef(channel, ref)
	if err != nil || !ok || m.Gone {
		return Message{}, false
	}
	return read(m), true
}

// End is the number of channel's last message.
func (s *Service) End(channel string) int64 {
	n, _ := s.st.ChannelEnd(channel)
	return n
}

// Edit changes the words of message seq; Drop takes it back.
func (s *Service) Edit(channel string, seq int64, text string) error {
	if err := s.st.EditChannelMessage(channel, seq, text); err != nil {
		return err
	}
	if m, ok := s.Get(channel, seq); ok {
		s.notifyList(m)
	}
	return nil
}

func (s *Service) Drop(channel string, seq int64) error {
	return s.st.DropChannelMessage(channel, seq)
}

// Unsay takes back a message that was not sent after all: gone, and the same input sent again
// is a new message.
func (s *Service) Unsay(channel string, seq int64) {
	if err := s.st.ForgetChannelMessage(channel, seq); err != nil {
		s.logf("channel %s: taking %d back: %v", channel, seq, err)
	}
}

// Same: a block's (cut) text and what the agent said are the same message.
func Same(a, b string) bool {
	norm := func(t string) string {
		r := []rune(strings.TrimSpace(transcript.WithoutNameLines(t)))
		if len(r) > 200 {
			r = r[:200]
		}
		return string(r)
	}
	return a != "" && b != "" && norm(a) == norm(b)
}

// Begin: session's agent says text in channel ch, where its turn was called (docs/route.md): a
// message of it now; writing: it is still writing it, text what there is so far. pre: the
// message made for it as its turn began (BeginWork), of no words yet: these words are its.
func (s *Service) Begin(ch, session, text string, writing bool, pre int64) (Message, error) {
	if pre != 0 {
		unlock := s.lock(ch)
		m, ok := s.words(ch, pre, text, writing)
		unlock()
		if ok {
			s.notifyList(m)
			return m, nil
		}
	}
	m, _, err := s.add(Message{ChannelMessage: store.ChannelMessage{Channel: ch, Author: store.AgentMember(session), Kind: KindSaid, Text: text},
		D: Data{Session: session, Writing: writing}})
	return m, err
}

// words gives message seq of ch, one of no words (KindWork), its words: an agent's words from
// now (KindSaid), text, being written or whole; the work it carried so far stays where it did
// some. With the channel's lock held.
func (s *Service) words(ch string, seq int64, text string, writing bool) (Message, bool) {
	m, ok := s.Get(ch, seq)
	if !ok || m.Kind != KindWork {
		return Message{}, false
	}
	if err := s.st.SetChannelMessageKind(ch, seq, KindSaid); err != nil {
		s.logf("channel %s: message %d: %v", ch, seq, err)
		return Message{}, false
	}
	m.Kind = KindSaid
	if err := s.st.EditChannelMessage(ch, seq, text); err != nil {
		s.logf("channel %s: message %d: %v", ch, seq, err)
	}
	m.Text = text
	m.D.Writing = writing
	if m.D.Work != nil && m.D.Work.Steps == 0 {
		m.D.Work = nil
	}
	if err := s.st.SetChannelMessageData(ch, seq, m.D.encode()); err != nil {
		s.logf("channel %s: message %d: %v", ch, seq, err)
	}
	return m, true
}

// Forget takes message seq of ch away as one never said (a message made as a turn began, of a
// turn that said and did nothing).
func (s *Service) Forget(ch string, seq int64) {
	if err := s.st.ForgetChannelMessage(ch, seq); err != nil {
		s.logf("channel %s: message %d: %v", ch, seq, err)
	}
}

// Wrote: message seq of channel ch is written whole, text its words.
func (s *Service) Wrote(ch string, seq int64, text string) (Message, bool) {
	unlock := s.lock(ch)
	m, ok := s.Get(ch, seq)
	if !ok {
		unlock()
		return Message{}, false
	}
	if m.Text != text {
		if err := s.st.EditChannelMessage(ch, seq, text); err != nil {
			s.logf("channel %s: message %d: %v", ch, seq, err)
		}
		m.Text = text
	}
	if m.D.Writing {
		m.D.Writing = false
		if err := s.st.SetChannelMessageData(ch, seq, m.D.encode()); err != nil {
			s.logf("channel %s: message %d: %v", ch, seq, err)
		}
	}
	unlock()
	s.notifyList(m)
	return m, true
}

// BeginWork: session's agent is at work in its turn, called in channel ch, and has said nothing
// in it: a message of no words there that carries the work.
func (s *Service) BeginWork(ch, session string, w Work) (Message, error) {
	m, _, err := s.add(Message{ChannelMessage: store.ChannelMessage{Channel: ch, Author: store.AgentMember(session), Kind: KindWork,
		Ref: fmt.Sprintf("w:%s:%d", session, time.Now().UnixNano())}, D: Data{Session: session, Work: &w}})
	return m, err
}

// SetWork changes the work message seq of channel ch carries: f is given what it has (never
// nil) and changes it.
func (s *Service) SetWork(ch string, seq int64, f func(*Work)) (Message, bool) {
	defer s.lock(ch)()
	m, ok := s.Get(ch, seq)
	if !ok {
		return Message{}, false
	}
	if m.D.Work == nil {
		m.D.Work = &Work{}
	}
	f(m.D.Work)
	if err := s.st.SetChannelMessageData(ch, seq, m.D.encode()); err != nil {
		s.logf("channel %s: message %d: %v", ch, seq, err)
	}
	return m, true
}

// SettleLive: nothing is being written and no work runs: what a stop of Iridium left marked so
// is as it was left. Once, as it starts.
func (s *Service) SettleLive() {
	if err := s.st.SettleLiveMessages(); err != nil {
		s.logf("channel: settling what was live: %v", err)
	}
}

// Revise changes message seq of channel ch: its words, where text is not nil; its data, by f
// (nil: as it is).
func (s *Service) Revise(ch string, seq int64, text *string, f func(*Data)) (Message, bool) {
	unlock := s.lock(ch)
	m, ok := s.Get(ch, seq)
	if !ok {
		unlock()
		return Message{}, false
	}
	if text != nil && m.Text != *text {
		if err := s.st.EditChannelMessage(ch, seq, *text); err != nil {
			s.logf("channel %s: message %d: %v", ch, seq, err)
		}
		m.Text = *text
	}
	if f != nil {
		f(&m.D)
	}
	if f != nil {
		if err := s.st.SetChannelMessageData(ch, seq, m.D.encode()); err != nil {
			s.logf("channel %s: message %d: %v", ch, seq, err)
		}
	}
	unlock()
	if text != nil {
		s.notifyList(m)
	}
	return m, true
}
