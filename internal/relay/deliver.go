package relay

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kumoSleeping/iridium/internal/activity"
	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/ctx/assemble"
	"github.com/kumoSleeping/iridium/internal/ctx/strategy"
	"github.com/kumoSleeping/iridium/internal/deliver"
	"github.com/kumoSleeping/iridium/internal/gate"
	"github.com/kumoSleeping/iridium/internal/place"
	"github.com/kumoSleeping/iridium/internal/route"
	"github.com/kumoSleeping/iridium/internal/satori"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// Agents are channel ch's agents as the rules see them (those that count: one whose session
// is in the archive is given nothing), and every agent's member row, its name and what calls it
// there with it (channel.Service.Named).
func (r *Relay) Agents(ch string) ([]deliver.Agent, map[string]channel.Member) {
	ms, _ := r.log.Named(ch)
	var out []deliver.Agent
	by := map[string]channel.Member{}
	for _, m := range ms {
		if m.Agent() {
			by[m.Session] = m
			if r.Counts(m.Session) {
				out = append(out, deliver.Agent{Session: m.Session, Call: m.Call, On: m.On()})
			}
		}
	}
	return out, by
}

// BehindMax is how many messages an agent may not have seen of a channel and still speak in it
// with ir; with more, or with one that names it, it is told to read them first.
const BehindMax = 12

// BehindError refuses an agent's ir: what it has not seen of the channel, as it is told.
type BehindError struct{ Text string }

func (e *BehindError) Error() string { return e.Text }

// Wakes are the agents of ch a message with words text wakes (deliver.Route), said by from,
// whose turn (an agent's, a script's) stands at l in the channel's run. A person's begins a run
// and wakes whom the rules give it; past MaxHops in a row, or MaxIdle of words alone, nobody is
// woken. limit: someone was to be woken and nobody is, for the limit reached (0: none was).
func (r *Relay) Wakes(text string, from deliver.From, l Link, list []deliver.Agent) (wake, named []string, texts map[string][]api.Trigger, limit int) {
	// <at> written in the words calls as "@" and what calls the agent does (Markdown and
	// Satori's elements mixed). In a forward only an <at> element calls, its words' "@name" no
	// one (satori.ForwardCalls).
	text = satori.AtWords(satori.ForwardCalls(text), CallOf(list))
	d := deliver.Route(text, from, list)
	if !Passes(from) || len(d.Wake) == 0 || (l.Hop < deliver.MaxHops && l.Idle < deliver.MaxIdle) {
		return d.Wake, d.Named, d.Texts, 0
	}
	if l.Hop >= deliver.MaxHops {
		return nil, d.Named, nil, deliver.MaxHops
	}
	return nil, d.Named, nil, -deliver.MaxIdle
}

// CallOf is what calls each of list's agents (deliver.Agent.Call), by its session, for
// satori.AtWords: "" for one not in list.
func CallOf(list []deliver.Agent) func(session string) string {
	return func(session string) string {
		for _, a := range list {
			if a.Session == session {
				return a.Call
			}
		}
		return ""
	}
}

// errTooFar refuses an agent's ir: limit agents in a row passed the message on (a negative
// limit: that many with words alone).
func errTooFar(limit int) error {
	if limit < 0 {
		return fmt.Errorf("%w: agents have woken one another %d times in a row with words alone; paused till a person goes on (继续)", session.ErrBadRequest, -limit)
	}
	return fmt.Errorf("%w: agents have woken one another %d times in a row; paused till a person goes on (继续)", session.ErrBadRequest, limit)
}

// Stopped says in channel ch that message seq was not passed on: limit agents in a row had (a
// negative limit: that many with words alone). A person goes on with 继续 (goOn).
func (r *Relay) Stopped(ch string, seq int64, limit int, origin string) {
	text, ev := fmt.Sprintf("已连续协作 %d 轮，已暂停 #%d", limit, seq), &channel.Event{Type: "stopped", Seq: seq, Count: limit}
	if limit < 0 {
		text, ev.Count, ev.Reason = fmt.Sprintf("已连续 %d 轮只有对话，已暂停 #%d", -limit, seq), -limit, "idle"
	}
	r.out.Note(ch, text, origin, ev)
}

// channelPlace is the folder of channel ch.
func (r *Relay) channelPlace(ch string) (place.Place, bool) {
	if c, ok := r.log.Channel(ch); ok && c.Cwd != "" {
		return place.Place{App: c.Machine, Path: c.Cwd}, true
	}
	return place.Place{}, false
}

// placeWords is p as an agent is told it: its computer by the name its app goes by now.
func (r *Relay) placeWords(p place.Place) string {
	return place.Format(p, r.host.EndpointName)
}

// samePlace: a and b are one folder of one computer, however its end and its separators are
// written.
func samePlace(a, b place.Place) bool {
	norm := func(p place.Place) string { return strings.TrimRight(place.Key(p), "/") }
	return a.App == b.App && norm(a) == norm(b)
}

// lastInjection is the record of the last message channel ch gave session's agent, if it is
// kept (not what its ir was answered with there). sameChannel reports whether the agent's
// immediately preceding message/turn injection across all channels was already in ch.
func (r *Relay) lastInjection(session, ch string) (rec assemble.Record, sameChannel bool, ok bool) {
	rows, err := r.st.Injections(session, 0)
	if err != nil {
		return assemble.Record{}, false, false
	}
	seenLast, lastCh := false, ""
	for _, in := range rows {
		var rec assemble.Record
		if json.Unmarshal([]byte(in.Record), &rec) != nil {
			if in.Channel == ch {
				return assemble.Record{}, false, false
			}
			continue
		}
		if !seenLast && (rec.Kind == assemble.KindTurnPrefix || rec.Kind == assemble.KindMessage) {
			seenLast, lastCh = true, in.Channel
		}
		if in.Channel != ch || rec.Kind != assemble.KindTurnPrefix {
			continue
		}
		return rec, seenLast && lastCh == ch, true
	}
	return assemble.Record{}, false, false
}

// irGiven keeps what session's ir was answered with in channel ch (what was said there since it
// last read it, a send refused): it is in the agent's context as much as a message is.
func (r *Relay) irGiven(session, ch string, in assemble.Injection) {
	b, err := json.Marshal(in.Record())
	if err != nil {
		return
	}
	if err := r.st.AddInjection(store.Injection{Session: session, Channel: ch, Record: string(b)}); err != nil {
		r.logf("relay: channel %s: keeping what %s's ir was answered: %v", ch, session, err)
	}
}

// compactedSince: session's agent compacted its context after line of its record.
func (r *Relay) compactedSince(session string, line int64) bool {
	for at := line; ; {
		p, err := r.ss.Messages(session, -1, at)
		if err != nil {
			return true // not known: as if it had
		}
		for _, b := range p.Blocks {
			if b.Kind == api.BlockKindSystem && b.Event == api.SystemEventCompact {
				return true
			}
		}
		if len(p.Blocks) == 0 || p.End <= at {
			return false
		}
		at = p.End
	}
}

// titleFor is channel ch's title as agent me (session to) gets message said, and whether it is
// that agent's to give it: to one agent only, the first the message calls by @ (any it reaches,
// called by none); not at a greeting, not once people named it (kumo, 2026-11-26).
func (r *Relay) titleFor(ch, said string, list []deliver.Agent, me channel.Member) (string, bool) {
	if at := deliver.Called(satori.AtWords(said, CallOf(list)), list); len(at) > 0 && at[0] != me.Session {
		return "", false
	}
	if strings.HasSuffix(said, GreetAsk) {
		return "", false
	}
	o := r.st.Overlay(ch)
	if o.Name != "" && !o.AgentNamed {
		return "", false
	}
	title := o.Name
	if title == "" {
		if c := r.host.Title(ch); c != ch {
			title = c
		}
	}
	return title, true
}

// titleNow is the channel's title (titleFor's) to put after the message the agent of session to
// gets, when it is due (session.TitleDue: every few messages, after a compaction).
func (r *Relay) titleNow(ch, to, title string) (assemble.Injection, bool) {
	// One with no title yet is told so at each message, not every few (kumo, 2026-11-26: a
	// channel stayed untitled through its first four).
	if title != "" && !r.host.TitleDue(to) {
		return assemble.Injection{}, false
	}
	t, err := assemble.TitleNowOf(title, ch)
	if err != nil {
		return assemble.Injection{}, false
	}
	r.host.TitleGiven(to)
	return t, true
}

// GreetAsk is how a greeting's words end, after who invited the agent: a greeting is no work to
// title the channel by.
const GreetAsk = " 邀请你加入了这个频道。用一两句话跟大家打个招呼，说说你是谁。"

// WhoOf is the name a message's author goes by in the channel: what an agent is shown as (its
// nick, else its name), a person's tag.
func WhoOf(m channel.Message, by map[string]channel.Member) string {
	if id, ok := store.SessionOfMember(m.Author); ok {
		if a, ok := by[id]; ok {
			return a.Shown()
		}
		return "agent"
	}
	return cmp.Or(m.Name, m.Author)
}

// called is agent m as the channel's context lists it, and as itself is told it (You): what
// calls it; where that is its user id (no nick, a name another goes by too), its name before it,
// "Opus 5.5 (agent:<session>)", so that it is called by the id (<at id/>, "@agent:<session>").
func called(m channel.Member) string {
	if m.Call == deliver.IDCall(m.Session) {
		return cmp.Or(m.Nick, m.Name, "agent") + " (" + m.Call + ")"
	}
	return m.Call
}

// Delivery is a message of a channel given to an agent: message Seq of Channel (Said: its words
// as the agent gets them) to the agent of session To, under its number, with what the channel said
// since the agent last read it. Input: the id of the input it was sent as ("" none); From: who it
// is from, as sessions.Sessions.SendAs takes it; Link: where the turn it begins stands in the
// channel's run; React: what is given is a reaction to message Seq, not the message: the
// reaction's line, with what was said since the agent last read the channel, all of it, before
// or after Seq (docs/channels.md "表情"); Origin: whose the turn it begins is (nil no one's).
type Delivery struct {
	Channel, To string
	Seq         int64
	Said, Input string
	From        string
	Images      []agent.Image
	Link        Link
	React       *assemble.Reaction
	Origin      *gate.Identity
}

// Deliver gives d to its agent: whether it waits in its queue.
func (r *Relay) Deliver(ctx context.Context, d Delivery) (bool, error) {
	ch, to, seq, said, input, from, images, lk, react, origin := d.Channel, d.To, d.Seq, d.Said, d.Input, d.From, d.Images, d.Link, d.React, d.Origin
	// One at a time for an agent: each is given what it has not seen, once.
	defer r.Chain.lock(to)()
	said = satori.ForwardWords(said) // a forward in it as lines
	list, by := r.Agents(ch)
	me, ok := by[to]
	if !ok {
		return false, channel.ErrNoMember
	}
	before := seq
	if react != nil {
		before = 0
	}
	unseen, did, work, _, upTo, err := r.unread(ch, me, before, by)
	if err != nil {
		return false, err
	}
	// Told which channel this is of and that what it writes is said there as it writes it; with
	// ir, also that ir is for speaking elsewhere.
	cc := assemble.Channel{ID: ch, Name: r.host.ChannelName(ch), You: called(me), Plan: strategy.Fold(unseen, strategy.Default), Pull: r.host.HasIR(to), Zone: time.Local, Did: did, Session: to}
	for _, a := range list {
		if a.Session == to {
			continue
		}
		// And what it has done since it last spoke.
		sum := r.log.Doing(a.Session)
		sum.First = 0
		if w := work[a.Session]; w != nil {
			w.Sum(sum)
			sum = *w
		}
		// At another machine: its files are there.
		if st, err := r.ss.State(a.Session); err == nil && st.Machine != "" {
			place := st.Machine
			if name := r.host.EndpointName(st.Machine); name != "" {
				place = name
			}
			sum = sum.At(place)
		}
		cc.Work = append(cc.Work, assemble.Work{Who: by[a.Session].Shown(), Did: sum})
	}
	if st, err := r.ss.State(to); err == nil && st.Machine != "" && !r.host.HasIR(to) {
		cc.Pull = false // at another machine, with no ir to read the channel with
	}
	// No nick yet (it goes by the name Iridium gave it): it gives itself one first, where it has
	// ir to (docs/channels.md "称呼"). Its driver knows nothing of it.
	cc.Rename = me.Nick == "" && r.host.HasIR(to)
	// The channel has no title yet and it is this agent's to give: a to-do at the context's top,
	// each turn till it has one (with its nick, where that is a default one).
	title, titles := "", false
	if react == nil {
		title, titles = r.titleFor(ch, said, list, me)
	}
	cc.Untitled = titles && title == "" && r.host.HasIR(to)
	// Where the channel is, and each agent that works elsewhere (the user, 2026-11-18).
	home, homeOK := r.channelPlace(ch)
	if homeOK {
		cc.Place = r.placeWords(home)
	}
	var keys []string
	for _, a := range list {
		ca := assemble.ChannelAgent{Nick: called(by[a.Session])}
		if st, err := r.ss.State(a.Session); err == nil {
			ca.Agent, ca.Model, ca.Effort = string(st.Agent), satori.ModelID(*st), cmp.Or(st.Effort, st.EffortNow)
			// Run by another Iridium: it works there, not in the channel's folder.
			if app, ok := r.host.Far(a.Session); ok {
				name := r.host.EndpointName(app)
				ca.At = name + ", another Iridium"
				if a.Session == to {
					cc.Linked, cc.Here = name, r.host.OwnName()
				}
			} else if at := (place.Place{App: st.Machine, Path: st.Cwd}); homeOK && st.Cwd != "" && !samePlace(at, home) {
				ca.At = r.placeWords(at)
				if a.Session == to {
					cc.At = ca.At
				}
			}
		}
		ca.Recv = r.host.TriggerWords(a.On)
		cc.Agents = append(cc.Agents, ca)
		keys = append(keys, a.Session+"="+channel.EncodeTriggers(a.On)+"@"+ca.At)
	}
	// The scripts IR runs there: their names and triggers are part of the standing words.
	if xs, err := r.st.Scripts(ch); err == nil {
		for _, x := range xs {
			if !x.Enabled {
				continue
			}
			on := r.host.TriggerWords(ScriptTriggers(x))
			cc.Scripts = append(cc.Scripts, assemble.ChannelScript{Name: x.Name, On: on})
			keys = append(keys, "script:"+x.Name+"="+on)
		}
	}
	slices.Sort(keys)
	cc.Key = strings.Join(keys, ",")
	cc.Changes = append(cc.Changes, r.host.ProfileChanges(ch, to)...)
	// The message it answers, if it answers one: a line of it before its words.
	if m, ok := r.log.Get(ch, seq); ok && m.D.Quote > 0 && react == nil {
		if q, ok := r.log.Get(ch, m.D.Quote); ok {
			cc.Quote = &assemble.Quote{Seq: q.Seq, Who: WhoOf(q, by), Text: satori.ForwardWords(q.Text)}
		}
	}
	// What it was given and was taken back since it was last given something here. This giving is
	// of now, as they are looked for: stamped once its words were made, one taken back between was
	// before it, and never told (TestReactionsAndRecall failed three times in ten of it). Stamped
	// and looked for as one (channel.Given): one taken back meanwhile is seen now or stamped after.
	var givenAt int64
	r.log.Given(func(at int64) {
		givenAt, cc.Recalled, cc.Edited = at, r.host.Recalled(to, ch, me.Seen), r.host.Edited(to, ch, me.Seen)
	})
	var line int64 // where its record is as it is given this
	if st, err := r.ss.State(to); err == nil {
		line = st.End
	}
	// The standing words again only when they changed, were never given here, or may be gone
	// from the agent's context since (a compaction): docs/channels.md "增量".
	static := assemble.ChannelStaticKey(cc)
	last, sameCh, known := r.lastInjection(to, ch)
	known = known && !r.compactedSince(to, last.Line)
	if known && last.Static == static {
		cc.Brief = true
		cc.SameChannel = sameCh
	}
	// The terminals still running, its own and the channel's (docs/term.md "给 agent 的话"): told
	// when they are not the ones it knows of, and those ended since with them. Not with a
	// reaction, which is kept as no turn's words.
	var termIDs []string
	if react == nil {
		running := r.host.Terms(to, ch, origin)
		for _, t := range running {
			termIDs = append(termIDs, t.ID)
		}
		var told []string
		if known {
			told = last.Terms
		}
		if !slices.Equal(told, termIDs) {
			cc.Terms, cc.TermsEnded = running, r.host.TermsEnded(told, termIDs)
		}
	}
	var in assemble.Injection
	if react != nil {
		in, err = assemble.ChannelReaction(cc, *react)
	} else {
		in, err = assemble.ChannelTurn(cc, seq, said, input)
	}
	if err != nil {
		return false, err
	}
	// Iridium's lines waiting for it (a credential stored here: session/hints.go), once.
	if t, ok := r.host.TakeHints(to); ok {
		in = in.Then(t)
	}
	if titles {
		if t, ok := r.titleNow(ch, to, title); ok {
			in = in.Then(t)
		}
	}
	id := session.NewInputID()
	rec := in.Record()
	rec.Static, rec.Full, rec.Line, rec.Terms = static, !cc.Brief, line, termIDs
	if rec, err := json.Marshal(rec); err == nil {
		if err := r.st.AddInjection(store.Injection{Session: to, Channel: ch, Input: id, Seq: seq, At: givenAt, Record: string(rec)}); err != nil {
			r.logf("relay: channel %s: keeping what %s was given: %v", ch, to, err)
		}
	}
	// Whose it is, noted before it is given: the turn it begins or joins is (at most) theirs. None:
	// no one's (a subscription's event, a script's words), as a turn the agent begins itself.
	if origin != nil {
		r.host.NoteInput(to, id, *origin)
	}
	// At work for another channel: not joined into that turn. It waits for the turn's end and is
	// a turn of its own after it, so that what the agent writes for each channel is said in that
	// channel (kumo, 2026-12-05: joined into the turn, all it wrote from then on, the answer to
	// the first channel too, was said in the second). For the channel it is at work for, and in
	// a turn no channel called it for, it joins the turn as before.
	steer := true
	if c, ok := r.route.Working(to); ok && c.Channel != ch {
		steer = false
	}
	// The call made before it is given: the turn that takes it is told as it is (route.Watch).
	call, err := r.route.Add(route.Call{Session: to, Input: id, Channel: ch, Seq: seq, Line: line, React: react != nil})
	if err != nil {
		r.logf("relay: channel %s: keeping the call of %s: %v", ch, to, err)
	}
	_, queued, err := r.ss.SendAs(ctx, to, id, in.String(), r.host.CallBy(session.Call{Channel: ch, Seq: seq, From: from}, origin), steer, images...)
	if err != nil {
		r.route.Drop(call)
		r.host.UnnoteInput(id)
		// Not given: not kept as given, or the next time would take the standing words as had.
		if err := r.st.RemoveInjection(to, id); err != nil {
			r.logf("relay: channel %s: forgetting what %s was not given: %v", ch, to, err)
		}
		return false, err
	}
	if react != nil {
		r.seen(ch, to, upTo)
	} else {
		r.seen(ch, to, seq)
	}
	r.Chain.pass(ch, to, lk)
	return queued, nil
}

// overhear delivers a short, marked excerpt of an unmentioned human channel message to any agent
// of ch that is actively running a turn for ch right now and was not already woken by it.
// Attachments are listed by filename only, long text is clipped, and idle agents are untouched.
func (r *Relay) overhear(ctx context.Context, ch string, seq int64, raw string, files []api.FileRef, who string, wake []string, list []deliver.Agent) {
	body := fileNames(satori.ForwardWords(raw), files)
	if strings.TrimSpace(body) == "" {
		return
	}
	at := time.Now().UnixMilli()
	if m, ok := r.log.Get(ch, seq); ok && m.At > 0 {
		at = m.At
	}
	for _, a := range list {
		if slices.Contains(wake, a.Session) {
			continue
		}
		r.overhearOne(ctx, ch, a.Session, seq, who, at, body)
	}
}

func (r *Relay) overhearOne(ctx context.Context, ch, to string, seq int64, who string, at int64, body string) {
	defer r.Chain.lock(to)()
	_, by := r.Agents(ch)
	me, ok := by[to]
	if !ok {
		return
	}
	if r.route.Current(to) != ch {
		return
	}
	pull := r.host.HasIR(to)
	if st, err := r.ss.State(to); err == nil && st.Machine != "" && !pull {
		pull = false
	}
	in, err := assemble.ChannelOverhear(assemble.Overhear{
		Channel: ch,
		Session: to,
		Seq:     seq,
		Who:     who,
		At:      at,
		Text:    body,
		Pull:    pull,
		Zone:    time.Local,
	})
	if err != nil {
		return
	}
	unseen, _, _, _, _, uerr := r.unread(ch, me, seq, by)
	id := session.NewInputID()
	sent, err := r.ss.SendIfRunning(ctx, to, id, in)
	if err != nil {
		r.logf("relay: channel %s: overhear %d to %s: %v", ch, seq, to, err)
		return
	}
	if !sent {
		return
	}
	if rec, err := json.Marshal(in.Record()); err == nil {
		if err := r.st.AddInjection(store.Injection{Session: to, Channel: ch, Input: id, Seq: seq, At: at, Record: string(rec)}); err != nil {
			r.logf("relay: channel %s: keeping overhear %d to %s: %v", ch, seq, to, err)
		}
	}
	if uerr == nil && len(unseen) == 0 {
		r.seen(ch, to, seq)
	}
}

// unread are the messages of ch that me has not seen, below number before (0: all there are),
// others' only: as the plan of what to give takes them; did, what an agent did before saying
// one, by its number; work, by agent session, all it did over them; named: one of them names
// me; upTo: the number of the last one looked at (me's place, if none): how far me has the
// channel once given these.
func (r *Relay) unread(ch string, me channel.Member, before int64, by map[string]channel.Member) (msgs []strategy.Msg, did map[int64]activity.Activity, work map[string]*activity.Activity, named bool, upTo int64, err error) {
	rows, err := r.log.Between(ch, me.Seen, before, 2000)
	if err != nil {
		return nil, nil, nil, false, 0, err
	}
	did, work, upTo = map[int64]activity.Activity{}, map[string]*activity.Activity{}, me.Seen
	self := []deliver.Agent{{Session: me.Session, Call: me.Call}}
	calls := CallOf(self)
	for _, m := range rows {
		// One an agent is writing now is not said yet: it, and what came after it, is given
		// once it is whole (docs/next/ui.md).
		if m.D.Writing && m.Author != me.Member {
			break
		}
		upTo = max(upTo, m.Seq)
		if m.Author == me.Member || (m.Kind != channel.KindUser && m.Kind != channel.KindSaid) {
			continue
		}
		// An ask of an agent of another Iridium, carried here before 0.2.108 (channel.Data.Far):
		// a card for the people here, not its login's words.
		if m.D.Far && m.D.Asked != nil {
			continue
		}
		id, agent := store.SessionOfMember(m.Author)
		msgs = append(msgs, strategy.Msg{Seq: m.Seq, Who: WhoOf(m, by), Agent: agent, Text: fileNames(satori.ForwardWords(m.Text), m.D.Files), At: m.At})
		if slices.Contains(deliver.Called(satori.AtWords(m.Text, calls), self), me.Session) {
			named = true
		}
		if a := m.D.Activity; agent && a != nil {
			did[m.Seq] = *a
			if work[id] == nil {
				work[id] = &activity.Activity{}
			}
			work[id].Sum(*a)
		}
	}
	return msgs, did, work, named, upTo, nil
}

// fileLine is a line that names a file by its path ("[附件] `path`", an agent's "[文件] `path`").
var fileLine = regexp.MustCompile("^\\[(?:附件|文件|file|attachment)\\] `([^`]+)`$")

// fileNames is text, said earlier, as an agent is given it among what it has not read (kumo,
// 2026-11-16): its files by their names alone, not their paths, so that one it was not
// called by does not go and read them; message.get has them whole. The message that calls an
// agent keeps them (deliverTo's said).
func fileNames(text string, files []api.FileRef) string {
	var names []string
	var kept []string
	for _, l := range strings.Split(text, "\n") {
		if m := fileLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			names = append(names, filepath.Base(m[1]))
			continue
		}
		kept = append(kept, l)
	}
	for _, f := range files {
		if n := cmp.Or(f.Name, filepath.Base(f.Path)); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	out := strings.TrimSpace(strings.Join(kept, "\n"))
	if len(names) == 0 {
		return out
	}
	return strings.TrimSpace(out + "\n（附件：" + strings.Join(names, "、") + "）")
}

// Counts: session's agent, a member of a channel, is one it gives messages to: unless its
// session is in the archive (it is passed over until it is shown again) or gone.
func (r *Relay) Counts(session string) bool {
	st, err := r.ss.State(session)
	return err == nil && !st.Archived
}

// seen: session's agent was given channel ch up to message seq; the pages are told.
func (r *Relay) seen(ch, session string, seq int64) {
	r.log.Seen(ch, session, seq)
	r.host.ReadsChanged(ch)
}

// ScriptTriggers are what script x is set off by.
func ScriptTriggers(x store.Script) []api.Trigger {
	var on []api.Trigger
	_ = json.Unmarshal([]byte(x.Triggers), &on)
	if on == nil {
		on = []api.Trigger{}
	}
	return on
}
