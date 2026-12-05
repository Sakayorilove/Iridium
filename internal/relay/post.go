package relay

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/ctx/assemble"
	"github.com/kumoSleeping/iridium/internal/ctx/strategy"
	"github.com/kumoSleeping/iridium/internal/deliver"
	"github.com/kumoSleeping/iridium/internal/gate"
	"github.com/kumoSleeping/iridium/internal/route"
	"github.com/kumoSleeping/iridium/internal/satori"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// Post is a message said in a channel (Satori's message.create, a person's, an app's login's, an
// agent's ir), its sayer's rights checked already.
type Post struct {
	Channel string
	// Text: its words as written; Given, as the agents it wakes get them (its files named);
	// Images, the images it carries to them; Files, its files as the page draws them.
	Text, Given string
	Images      []agent.Image
	Files       []api.FileRef
	// ID: the input id it is sent as ("": one is made); Quote: the message it answers.
	ID    string
	Quote int64
	// From: who it is from as the agents get it (session.From); User: its author as told;
	// Member: the member that says it (a person's, an app's login's).
	From   string
	User   satori.User
	Member string
	// Session: the session whose agent's ir says it ("" none); By: who says it (the run's
	// origin); Origin: whose the turns it begins are; Device: the device it was said from.
	Session string
	By      string
	Origin  gate.Identity
	Device  string
	// May: its sayer may wake agent (named, subscribed).
	May func(agent string) error
}

// Post says p in its channel and gives it to the agents it wakes. An agent speaking with ir is
// held to what it has seen of the channel (docs/channels.md "发送检查"): with too much unseen, or
// one naming it, it is refused (BehindError) and given what it missed. A person needs the right
// to wake each agent the message names; one that would merely receive everything is passed over
// without it.
func (r *Relay) Post(ctx context.Context, p Post) (api.SendReply, error) {
	ch := p.Channel
	list, _ := r.Agents(ch)
	// An agent of the channel speaking through ir: the run goes on, and it wakes only whom it names.
	sender, lk := "", Link{Origin: p.By}
	if p.Session != "" && r.log.In(ch, p.Session) {
		sender, lk = p.Session, r.Chain.Of(ch, p.Session)
		lk.Origin = cmp.Or(lk.Origin, p.By)
	}
	u := p.User
	unseen := ""
	var given int64 // how far the agent that speaks has been given the channel, once this is sent
	if sender != "" {
		u = satori.User{ID: store.AgentMember(sender)}
		_, by := r.Agents(ch)
		me := by[sender]
		// What it has not seen is given to it now: with the refusal, or with the answer once the
		// message is sent. Its place moves as far as what it is given, no further.
		msgs, did, _, named, upTo, err := r.unread(ch, me, 0, by)
		if err != nil {
			return api.SendReply{}, err
		}
		cc := assemble.Channel{ID: ch, Plan: strategy.Fold(msgs, strategy.Default), Zone: time.Local, Did: did, Session: sender}
		if named || len(msgs) > BehindMax {
			in, err := assemble.ChannelBehind(cc, len(msgs), named)
			if err != nil {
				return api.SendReply{}, err
			}
			r.irGiven(sender, ch, in)
			r.seen(ch, sender, upTo)
			return api.SendReply{}, &BehindError{in.String()}
		}
		if in, err := assemble.ChannelUnseen(cc); err == nil {
			unseen = in.String()
			if unseen != "" {
				r.irGiven(sender, ch, in)
			}
		}
		given = upTo
	}
	// Answering a message (<quote>): kept with it, and given to whom it wakes; it calls no one
	// (docs/channels.md "叫起谁": only the @ in the words do).
	var quote int64
	if p.Quote > 0 {
		q, ok := r.log.Get(ch, p.Quote)
		if !ok {
			return api.SendReply{}, fmt.Errorf("%w: quote: no message %d in the channel", session.ErrBadRequest, p.Quote)
		}
		quote = q.Seq
	}
	// An agent's words said with ir wake only whom they name (those subscribed to it, only its
	// turn's last: routeSaid).
	who := deliver.From{Member: p.Member, Session: sender, Quiet: sender != ""}
	if sender != "" {
		who.Member = store.AgentMember(sender)
	}
	routed, named, texts, limit := r.Wakes(p.Text, who, lk, list)
	if limit != 0 {
		return api.SendReply{}, errTooFar(limit)
	}
	var wake []string
	for _, t := range routed {
		if err := p.May(t); err != nil && sender == "" {
			if slices.Contains(named, t) {
				return api.SendReply{}, err
			}
			continue
		}
		wake = append(wake, t)
	}
	id := p.ID
	if id == "" {
		id = session.NewInputID()
	}
	// An agent's words are an agent's (kind "said"), marked as sent.
	of := channel.Data{Quote: quote, Sent: sender != ""}
	// Its files, as the page draws them (the words given to the agents name them already).
	of.Files = p.Files
	if sender != "" {
		// Where it is from: the stretch of the agent's own record since it was called here.
		of.Session = sender
		if sst, err := r.ss.State(sender); err == nil {
			of.To = sst.End
		}
		of.From = r.route.Spoke(sender, "", ch, of.To)
	}
	of.Device = p.Device
	seq := r.out.Input(ch, id, p.Text, u, lk.Origin, of)
	if seq == 0 {
		return api.SendReply{}, errors.New("the channel did not take the message")
	}
	// The logins it names have a mark (ats.go).
	author := ""
	if sender == "" {
		author = p.Member
	}
	marked := r.host.Names(ch, seq, p.Text, author)
	from := p.From
	// Said: a person's begins a new run.
	if sender == "" {
		lk = r.Chain.Person(ch, p.By)
		go r.host.Heard(ch, seq, p.Text, p.Member, u.Name, lk)
	} else {
		// An agent's words reach the others under what calls it, as routeSaid gives them, not
		// its ir's tag (a session's id: kumo, 2026-11-16).
		from = session.From(gate.HostID, "@"+r.log.Call(ch, sender))
	}
	out := api.SendReply{Input: id, Seq: seq, Said: true, Unseen: unseen}
	var firstErr error
	var failed []string
	sent := 0
	// The turn it begins is the sender's doing: the woken agent's ir acts as that login, the
	// channel's own agent's only when it is the one woken (origin.go).
	origin := p.Origin
	for _, t := range wake {
		queued, err := r.Deliver(ctx, Delivery{Channel: ch, To: t, Seq: seq, Said: p.Given + r.host.OnText(texts[t]), Input: id, From: from, Images: p.Images, Link: r.Chain.Reach(who, lk), Origin: &origin})
		if err != nil {
			r.logf("relay: channel %s: message %d to %s: %v", ch, seq, t, err)
			firstErr = cmp.Or(firstErr, err)
			failed = append(failed, t)
			continue
		}
		sent++
		out.Queued = out.Queued || queued
	}
	if sent == 0 && firstErr != nil {
		r.log.Unsay(ch, seq)
		r.host.Unnames(ch, seq, marked)
		return api.SendReply{}, firstErr
	}
	if sender == "" && len(named) == 0 {
		r.overhear(ctx, ch, seq, p.Text, of.Files, u.Name, wake, list)
	}
	if sender != "" {
		// Sent: it has what came back with the answer, and its own words where they follow.
		if seq == given+1 {
			given = seq
		}
		r.seen(ch, sender, given)
	}
	// Some got it, some not: said in the channel, where everyone sees whom it did not reach.
	_, by := r.Agents(ch)
	for _, t := range failed {
		r.out.Note(ch, fmt.Sprintf("未送达 #%d → @%s", seq, by[t].Shown()), lk.Origin, &channel.Event{Type: "undelivered", Seq: seq, Nick: by[t].Shown()})
	}
	return out, nil
}

// Command is the command text gives one agent of channel ch, if it is one (docs/channels.md
// "叫起谁"): "@<what calls it> /<command>" (its nick, its name, its user id; an <at> of it), the
// mention of exactly one of its agents and then the command, by a person (person); or
// "/<command>" alone where the channel has one agent. A command is /clear or one of the agent's
// own (its driver's: sessions.IsCommand). to: the agent's session; cmd: the command, the mention
// left out. It is not said in the channel, and wakes no one else: it goes to that agent alone.
// Several agents named, or words before the command: no command.
func (r *Relay) Command(ch, text string, person bool) (to, cmd string, ok bool) {
	list, _ := r.Agents(ch)
	text = strings.TrimSpace(satori.AtWords(text, CallOf(list)))
	agents := r.log.Agents(ch)
	switch {
	case strings.HasPrefix(text, "/"):
		if len(agents) != 1 {
			return "", "", false
		}
		to, cmd = agents[0], text
	case strings.HasPrefix(text, "@") && person:
		// The longest of the agents' calls the words begin with, a space after it.
		long := 0
		for _, a := range list {
			for _, call := range []string{a.Call, deliver.IDCall(a.Session)} {
				end := 1 + len(call)
				if call == "" || len(text) <= end || len(call) <= long || !strings.EqualFold(text[1:end], call) {
					continue
				}
				if c, _ := utf8.DecodeRuneInString(text[end:]); !unicode.IsSpace(c) {
					continue
				}
				if rest := strings.TrimSpace(text[end:]); strings.HasPrefix(rest, "/") {
					to, cmd, long = a.Session, rest, len(call)
				}
			}
		}
		if to == "" {
			return "", "", false
		}
	default:
		return "", "", false
	}
	return to, cmd, r.IsCommand(to, cmd)
}

// IsCommand: text is /clear or a command of session id's agent, which goes straight to it.
func (r *Relay) IsCommand(id, text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "/") && (session.IsClear(text) || r.ss.IsCommand(id, text))
}

// goOns are the messages a person went on with (GoOn), by channel and number: once each.
type goOns struct {
	mu   sync.Mutex
	done map[string]bool
}

// ErrNotAgents: what a person went on with is no agent's words of the channel.
var ErrNotAgents = errors.New("seq: an agent's message of the channel")

// ErrGoneOn: what a person went on with was gone on with already.
var ErrGoneOn = errors.New("already gone on with")

// GoOn: a person (by, who goes by name) goes on where agents passing message seq of channel ch on
// were paused (继续; kumo, 2026-11-26): the run begins anew as their speaking begins it, and the
// message paused is passed on as it was to be. Once for each message.
func (r *Relay) GoOn(ch string, seq int64, by, name string) error {
	m, ok := r.log.Get(ch, seq)
	sender, agent := store.SessionOfMember(m.Author)
	if !ok || !agent || m.Kind != channel.KindSaid {
		return ErrNotAgents
	}
	key := fmt.Sprintf("%s %d", ch, m.Seq)
	r.goneOn.mu.Lock()
	again := r.goneOn.done[key]
	if r.goneOn.done == nil {
		r.goneOn.done = map[string]bool{}
	}
	r.goneOn.done[key] = true
	r.goneOn.mu.Unlock()
	if again {
		return ErrGoneOn
	}
	r.Chain.Person(ch, by)
	r.out.Note(ch, fmt.Sprintf("%s 已继续 #%d", name, m.Seq), by, &channel.Event{Type: "resumed", Seq: m.Seq, By: name})
	r.passOn(m, sender)
	return nil
}

// routeSaid: an agent said m in its turn, in the channel that called it (docs/route.md). Its
// place there goes past its own words where they follow what it was given; the agents it names
// are given it, and with its turn's last words (Final) those subscribed to it; after too many
// agents in a row, nobody is, and the channel says so.
func (r *Relay) routeSaid(m channel.Message) {
	sender, ok := store.SessionOfMember(m.Author)
	// What it sent with ir was given to whom it names as it was sent.
	if !ok || m.Kind != channel.KindSaid || m.D.Sent {
		return
	}
	if _, by := r.Agents(m.Channel); by[sender].Seen+1 == m.Seq {
		r.seen(m.Channel, sender, m.Seq)
	}
	// The logins it names (ats.go), once it is on its way to the agents it names: what is said
	// after it is told after this returns.
	defer r.host.Names(m.Channel, m.Seq, m.Text, "")
	if m.D.Final {
		go r.host.Heard(m.Channel, m.Seq, m.Text, m.Author, r.log.Shown(sender), r.Chain.Of(m.Channel, sender))
	}
	r.passOn(m, sender)
}

// passOn gives what agent sender said (m) to the agents it wakes in its channel of several; past
// the limit, to nobody, and the channel says it is paused.
func (r *Relay) passOn(m channel.Message, sender string) {
	list, by := r.Agents(m.Channel)
	if len(list) < 2 {
		return
	}
	lk := r.Chain.Of(m.Channel, sender)
	// Its turn's last words (Final) wake those subscribed to it too, and the scripts listening;
	// what it says on its way, only whom it names.
	who := deliver.From{Member: m.Author, Session: sender, Quiet: !m.D.Final}
	wake, _, texts, limit := r.Wakes(m.Text, who, lk, list)
	if limit != 0 {
		r.Stopped(m.Channel, m.Seq, limit, lk.Origin)
		return
	}
	if len(wake) == 0 {
		return
	}
	from := session.From(gate.HostID, "@"+by[sender].Call)
	// Its turn goes on for whom the sender's turn it was said in was for.
	o, ok := r.host.SaidOrigin(sender)
	if !ok {
		o = gate.HostIdentity
	}
	go func() {
		for _, t := range wake {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			_, err := r.Deliver(ctx, Delivery{Channel: m.Channel, To: t, Seq: m.Seq, Said: m.Text + r.host.OnText(texts[t]), From: from, Link: r.Chain.Reach(who, lk), Origin: &o})
			cancel()
			if err != nil {
				r.logf("relay: channel %s: message %d to %s: %v", m.Channel, m.Seq, t, err)
				r.out.Note(m.Channel, fmt.Sprintf("未送达 #%d → @%s：%s", m.Seq, by[t].Shown(), strings.TrimSpace(err.Error())), lk.Origin, &channel.Event{Type: "undelivered", Seq: m.Seq, Nick: by[t].Shown()})
				continue
			}
		}
	}()
}

// askCalls: ask a of an agent was made message seq of channel ch. One for manual mode calls the
// person as an @ does (Host.Names): the one who last spoke there before it, else the host.
func (r *Relay) askCalls(ch string, seq int64, a api.Ask) {
	if a.Kind != session.AskManual {
		return
	}
	who := gate.HostID
	if ms, err := r.log.List(ch, seq, -1, 50); err == nil {
		for i := len(ms) - 1; i >= 0; i-- {
			m := ms[i]
			if _, agent := store.SessionOfMember(m.Author); m.Kind == channel.KindUser && !agent && m.Author != "" {
				who = m.Author
				break
			}
		}
	}
	r.host.Names(ch, seq, fmt.Sprintf(`<at id="%s"/>`, who), "")
}

// relayHead is how a channel's message given to an agent begins ("#12: …").
var relayHead = regexp.MustCompile(`^#(\d+)(?:: | \[)`)

// RelayOf is what block b of session's record was given as by a channel (satori.Relayer): the
// messages it was given, read out of the text kept of it (assemble.Record.Messages: each as
// written there, not read again from the channel), the one that called it last. The injection is
// the one kept under the block's input (which channel it is of is read there, not guessed from
// the words); a block that names no input, the latest one for that number. Who said each is
// looked up by its number only for the id of its author. A record that cannot be read back
// (no text kept, a fragment changed since): the words that called it, as the record has them.
// None for a block that is no such message or whose record is no longer kept.
func (r *Relay) RelayOf(session string, b api.Block) (satori.Relay, bool) {
	m := relayHead.FindStringSubmatch(b.Text)
	if m == nil {
		return satori.Relay{}, false
	}
	seq, _ := strconv.ParseInt(m[1], 10, 64)
	rows, err := r.st.Injections(session, 0)
	if err != nil {
		return satori.Relay{}, false
	}
	ctxAt := strings.Index(b.Text, "\n\n<channel-context>\n")
	var rec assemble.Record
	ch, found := "", false
	for _, in := range rows {
		if in.Seq != seq || (b.ID != "" && in.Input != b.ID) {
			continue
		}
		if json.Unmarshal([]byte(in.Record), &rec) == nil && (ctxAt >= 0 || rec.Kind == assemble.KindTurnPrefix) {
			ch, found = in.Channel, true
			break
		}
	}
	if !found {
		return satori.Relay{}, false
	}
	_, by := r.Agents(ch)
	author := func(n int64) (string, string) {
		if cm, ok := r.log.Get(ch, n); ok {
			return cm.Author, WhoOf(cm, by)
		}
		return "", ""
	}
	out := satori.Relay{Channel: ch, Name: r.host.ChannelName(ch), Seq: seq}
	given, ok := rec.Messages()
	if !ok {
		words := strings.TrimPrefix(b.Text, "#"+m[1]+": ")
		if ctxAt >= 0 {
			words = words[:strings.Index(words, "\n\n<channel-context>\n")]
		}
		given = []assemble.Given{{ID: m[1], Seq: seq, Words: words}}
	}
	for _, g := range given {
		u := satori.User{Name: g.Who}
		if !g.Turn {
			id, who := author(g.Seq)
			u.ID = id
			if u.Name == "" {
				u.Name = who
			}
		}
		out.Msgs = append(out.Msgs, satori.RelayMsg{ID: g.ID, User: u, Text: g.Words, Turn: g.Turn})
	}
	return out, true
}

// EditGiven changes message seq of channel ch where it waits in the queues of the agents it
// was given to: each got it under an input of its own, which the injection kept of it names.
// Taken back (text nil), the agent was never given it: its call is closed, what it was given is
// forgotten, and its place in the channel is where it was before. may: the editor may wake
// that agent. How many queues had it.
func (r *Relay) EditGiven(ch string, seq int64, old string, text *string, may func(agent string) error) (int, error) {
	n := 0
	for _, id := range r.log.Agents(ch) {
		st, err := r.ss.State(id)
		if err != nil {
			continue
		}
		rows, err := r.st.Injections(id, 0)
		if err != nil {
			return n, err
		}
		for _, in := range rows {
			if in.Channel != ch || in.Seq != seq {
				continue
			}
			i := slices.IndexFunc(st.Queue, func(q api.Queued) bool { return q.ID == in.Input })
			if i < 0 {
				continue
			}
			if err := may(id); err != nil {
				return n, err
			}
			if text != nil {
				if err := r.ss.EditQueued(id, in.Input, givenWith(st.Queue[i].Text, seq, old, *text)); err != nil {
					return n, err
				}
				n++
				continue
			}
			if err := r.ss.DeleteQueued(id, in.Input); err != nil {
				return n, err
			}
			n++
			r.route.Close(id, func(c route.Call) bool { return c.Input == in.Input })
			if err := r.st.RemoveInjection(id, in.Input); err != nil {
				r.logf("relay: channel %s: forgetting what %s was not given: %v", ch, id, err)
			}
			var rec assemble.Record
			if json.Unmarshal([]byte(in.Record), &rec) == nil {
				r.log.Unseen(ch, id, firstGiven(rec, seq)-1)
				r.host.ReadsChanged(ch)
			}
		}
	}
	return n, nil
}

// Unqueue takes back input, a command said in channel ch to one of its agents (Command: no
// message of the channel; message.create named it by its input) while it still waits in that
// agent's queue. may: the caller may wake that agent. The agent it waited for; "" where none of
// ch's agents has it waiting (taken already, or no such command).
func (r *Relay) Unqueue(ch, input string, may func(agent string) error) (string, error) {
	if input == "" {
		return "", nil
	}
	for _, id := range r.log.Agents(ch) {
		st, err := r.ss.State(id)
		if err != nil || !slices.ContainsFunc(st.Queue, func(q api.Queued) bool { return q.ID == input && q.Channel == ch && q.Seq == 0 }) {
			continue
		}
		if err := may(id); err != nil {
			return "", err
		}
		if err := r.ss.DeleteQueued(id, input); err != nil {
			return "", err
		}
		r.host.UnnoteInput(input)
		return id, nil
	}
	return "", nil
}

// givenWith is given, what an agent gets for message seq of a channel ("#seq: " and the words
// old, then the channel's context), with the words text in old's place.
func givenWith(given string, seq int64, old, text string) string {
	head, rest := given, ""
	if at := strings.Index(given, "\n\n<channel-context>\n"); at >= 0 {
		head, rest = given[:at], given[at:]
	}
	if at := strings.LastIndex(head, old); old != "" && at >= 0 {
		return head[:at] + text + head[at+len(old):] + rest
	}
	return fmt.Sprintf("#%d: %s", seq, text) + rest
}

// firstGiven is the number of the first message record rec cites: where what the agent was
// given for message seq began.
func firstGiven(rec assemble.Record, seq int64) int64 {
	first := seq
	for _, p := range rec.Parts {
		if n, err := strconv.ParseInt(p.Values["from"], 10, 64); err == nil && n > 0 && p.Source == "prompts:channel.context.turn" {
			first = min(first, n)
		}
		for _, r := range p.Refs {
			if n, err := strconv.ParseInt(r.ID, 10, 64); err == nil && n > 0 && r.Kind == "message" {
				first = min(first, n)
			}
		}
	}
	return first
}
