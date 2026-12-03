package satori

import (
	"strconv"
	"strings"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// Messages as they are written (docs/next/ui.md): what an agent says in its turn is a message of
// its channel from the moment it begins to write it (message-created, _data.writing), changed as
// it grows (message-updated, the whole of it each time) and once more when it is whole. What it
// does after is that message's work (<iridium:work>), changed with each call; an agent that calls
// a tool before it said anything in its turn has a message of no words that carries it. A page
// draws nothing of an agent that is no message. These go to the connections that asked for them
// (Identify.Live); the others are told each message once, whole, as before.

// noticeWritten: the service's own, to itself: what an agent wrote since it was last told is
// told now (the pieces come faster than they are worth telling).
const noticeWritten session.NoticeKind = "satori:written"

// writeEvery is how often at most a message being written is told again.
const writeEvery = 120 * time.Millisecond

// saying is what an agent is at in its turn.
type saying struct {
	// seq: the message being written, 0 none; text, what there is of it; told, when it was
	// last told; due, a noticeWritten is on its way.
	seq  int64
	text strings.Builder
	told time.Time
	due  bool
	// carrier: the message of this turn that carries the work now (the last it said, or one of
	// no words), 0 none yet.
	carrier int64
	// last: the words of the last message it said in this turn.
	last string
	// pre: the message made as its turn began, of no words and no work yet: its first words are
	// that message's, or its first work; neither come, it is taken away again.
	pre int64
	// from: how far its record went when the message that carries the work began (or its turn,
	// for one of no words): where that work's steps begin, whatever of them the record has by
	// the time the first is told. hasFrom: whether from has been set (0 is valid for a new record).
	from    int64
	hasFrom bool
	// whole: the message being written was read in from the agent's record, whole, before it
	// was heard: nothing more of it is told till it is said.
	whole bool
}

func (s *Service) sayingOf(id string) *saying {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.live[id]
	if st == nil {
		st = &saying{}
		s.live[id] = st
	}
	return st
}

// workElement is the work a message carries, as an element after its words: running, steps,
// tool (the last call's name), ms, at, and from, to: the lines of the agent's record it spans.
func workElement(w *channel.Work) string {
	if w == nil || (w.Steps == 0 && !w.Running) {
		return ""
	}
	kv := []string{"steps", strconv.Itoa(w.Steps)}
	if w.Running {
		kv = append(kv, "running", "true")
	}
	if w.Tool != "" {
		kv = append(kv, "tool", w.Tool)
	}
	num := func(k string, n int64) {
		if n != 0 {
			kv = append(kv, k, strconv.FormatInt(n, 10))
		}
	}
	num("agents", int64(w.Agents))
	num("at", w.At)
	num("ms", w.Ms)
	kv = append(kv, "from", strconv.FormatInt(w.From, 10))
	num("to", w.To)
	return String([]Element{Tag(Adapter+":work", kv)})
}

// tellLive tells the connections that take messages live of m: typ message-created or
// message-updated; passing: it will be told again soon.
func (s *Service) tellLive(typ string, m channel.Message, passing bool, origin string) {
	if !s.tellLiveLocal(typ, m, passing, origin) {
		return
	}
	if s.onLive != nil && m.D.Session == m.Channel && !m.D.Sent {
		s.onLive(m, passing)
	}
}

// tellLiveLocal emits a live event to connections of m.Channel without relaying to onLive.
func (s *Service) tellLiveLocal(typ string, m channel.Message, passing bool, origin string) bool {
	st, err := s.b.Session(m.Channel)
	if err != nil {
		return false
	}
	msg := Message{ID: strconv.FormatInt(m.Seq, 10), Content: s.logContent(m), User: s.authorOf(m, nil), CreatedAt: m.At, Data: logData(m)}
	msg.Content += activityElement(m.D.Activity, false) + workElement(m.D.Work)
	if typ == "message-updated" {
		msg.UpdatedAt = time.Now().UnixMilli()
	}
	s.emitTo(toLive, passing, st.Session, fileOwner(m), Event{Type: typ, Message: &msg, User: msg.User}, s.logFiles(m), logData(m).Kind, origin)
	return true
}

// Twin: m, a message an agent is saying in its own channel, is said in channel ch too, where
// it was called (docs/channels.md "agent 写的话发到最近一次叫它的频道"): a message there from
// now, as it is so far, and its number. Settle makes it the one sent there once it is whole.
func (s *Service) Twin(ch string, m channel.Message, origin string) int64 {
	t, isNew, err := s.log.Say(channel.Message{ChannelMessage: store.ChannelMessage{Channel: ch, Author: m.Author, Kind: m.Kind, Text: m.Text,
		Ref: "t:" + m.Channel + ":" + strconv.FormatInt(m.Seq, 10), Origin: origin},
		D: channel.Data{Session: m.D.Session, Sent: true, Writing: m.D.Writing, Work: m.D.Work}})
	if err != nil || t.Seq == 0 {
		s.logf("satori: channel %s: %v", ch, err)
		return 0
	}
	if isNew {
		s.tellLive("message-created", t, false, origin)
	}
	return t.Seq
}

// sameWork reports whether two Work values carry the same live progress.
func sameWork(a, b *channel.Work) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// TwinNow: message seq of ch, the twin of m, is as m is now: its work; and, while it is still
// being written there, its words.
func (s *Service) TwinNow(ch string, seq int64, m channel.Message, passing bool, origin string) {
	cur, ok := s.log.Get(ch, seq)
	if !ok {
		return
	}
	if passing && !(cur.Kind == channel.KindWork && m.Kind == channel.KindSaid) {
		// Persist live work steps on the twin so an asynchronous Settle() or HTTP reload never
		// rolls steps back to 0 ("Thinking") and later jumps straight to many tools at once.
		if m.D.Work != nil && !sameWork(cur.D.Work, m.D.Work) {
			if t, ok := s.log.SetWork(ch, seq, func(w *channel.Work) {
				*w = *m.D.Work
			}); ok {
				cur = t
			}
		}
		if cur.D.Writing {
			cur.Text = m.Text
		}
		cur.D.Work = m.D.Work
		s.tellLive("message-updated", cur, true, origin)
		return
	}
	if cur.Kind == channel.KindWork && m.Kind == channel.KindSaid {
		if t, ok := s.log.Words(ch, seq, m.Text, m.D.Writing); ok {
			s.tellLive("message-updated", t, false, origin)
		}
		return
	}
	var text *string
	if cur.D.Writing {
		text = &m.Text
	}
	if t, ok := s.log.Revise(ch, seq, text, func(d *channel.Data) {
		if d.Writing {
			d.Writing = m.D.Writing
		}
		d.Work = m.D.Work
	}, ""); ok {
		s.tellLive("message-updated", t, false, origin)
	}
}

// Settle is Input for words an agent wrote that have a twin in the channel already (Twin):
// that message is the one sent, under input id, its words text and its data d (Sent; Final for
// its turn's last), and no other is made. Its number; 0 where the twin is gone (then Input).
func (s *Service) Settle(ss api.Session, twin int64, id, text string, origin string, d channel.Data) int64 {
	m, ok := s.log.Revise(ss.ID, twin, &text, func(old *channel.Data) {
		d.Work, d.Writing = old.Work, false
		*old = d
	}, id)
	if !ok {
		return 0
	}
	told := "progress"
	if d.Final {
		told = "reply"
	}
	s.tellSaid(m, told, origin)
	return m.Seq
}

// endOf is how far session id's record goes now: where what its agent does next begins.
func (s *Service) endOf(id string) int64 {
	if st, err := s.b.Session(id); err == nil {
		return st.End
	}
	return 0
}

// toolFrom is where a tool call begins in session id's record when st.from was not set before it
// (a turn running across a restart, or a tool call after a steered message): the call itself if
// the record already ends with it, else the record's end now.
func (s *Service) toolFrom(id, tool string) int64 {
	end := s.endOf(id)
	if end == 0 {
		return 0
	}
	p, err := s.b.Messages(id, -1, -1)
	if err != nil || len(p.Blocks) == 0 {
		return end
	}
	if last := p.Blocks[len(p.Blocks)-1]; last.Kind == api.BlockKindTool && (tool == "" || last.Name == tool) && last.Result == nil {
		if line, _, _ := strings.Cut(last.At, "."); line != "" {
			if n, err := strconv.ParseInt(line, 10, 64); err == nil {
				return n
			}
		}
	}
	return end
}

// settle: the work message seq of id's channel carries is done.
func (s *Service) settle(id string, seq int64, origin string) {
	s.settleAt(id, seq, s.endOf(id), origin)
}

// settleAt ends the work on message seq of id's channel with To capped at to (falling back to
// endOf(id) when to <= 0).
func (s *Service) settleAt(id string, seq, to int64, origin string) {
	if seq == 0 {
		return
	}
	cur, ok := s.log.Get(id, seq)
	if !ok || cur.D.Work == nil || !cur.D.Work.Running {
		return
	}
	if to <= 0 {
		to = s.endOf(id)
	}
	if m, ok := s.log.SetWork(id, seq, func(w *channel.Work) {
		w.Running = false
		if w.At != 0 {
			w.Ms = max(time.Now().UnixMilli()-w.At, 1)
		}
		w.To = to
	}); ok {
		s.tellLive("message-updated", m, false, origin)
	}
}

// userRecorded: id's agent genuinely accepted a user message into its transcript at [before, after).
// When the agent already had an active carrier in this turn, settle that carrier strictly before
// the user block and open a fresh pre-message starting at after so subsequent work/words appear
// directly below the user's message in both the agent's own channel and any shared channel twin
// (kumo, 2026-11-25).
func (s *Service) userRecorded(id string, before, after int64, origin string) {
	if s.log == nil {
		return
	}
	st := s.sayingOf(id)
	if st.carrier == 0 || st.seq != 0 {
		if after > 0 {
			st.from, st.hasFrom = after, true
			if st.carrier == 0 && st.pre != 0 {
				_, _ = s.log.SetWork(id, st.pre, func(w *channel.Work) {
					if w.Steps == 0 {
						w.From = after
					}
				})
			}
		}
		return
	}
	s.settleAt(id, st.carrier, before, origin)
	st.carrier = 0
	if after > 0 {
		st.from, st.hasFrom = after, true
	} else {
		st.from, st.hasFrom = s.endOf(id), true
	}
	if st.pre == 0 && s.log.Listening(id) {
		m, err := s.log.BeginWork(id, channel.Work{Running: true, At: time.Now().UnixMilli(), From: st.from})
		if err == nil && m.Seq != 0 {
			st.pre = m.Seq
			s.tellLive("message-created", m, false, origin)
		}
	}
}

// writing: session id's agent wrote piece of a message.
func (s *Service) writing(id, piece, origin string) {
	if s.log == nil || piece == "" || !s.log.Listening(id) {
		return
	}
	st := s.sayingOf(id)
	st.text.WriteString(piece)
	if st.seq == 0 {
		if strings.TrimSpace(st.text.String()) == "" {
			return // nothing to show yet
		}
		st.from, st.hasFrom = s.endOf(id), true
		pre := st.pre
		m, adopted, err := s.log.Begin(id, st.text.String(), true, s.heardOf(id), pre)
		if err != nil || m.Seq == 0 {
			s.logf("satori: channel of %s: %v", id, err)
			st.text.Reset()
			return
		}
		// It speaks again: what it did since it last spoke is done.
		s.settle(id, st.carrier, origin)
		st.seq, st.carrier, st.told, st.whole = m.Seq, m.Seq, time.Now(), adopted
		s.begun(id, pre, m, origin)
		return
	}
	if st.whole {
		return
	}
	if time.Since(st.told) >= writeEvery {
		s.written(id, origin)
		return
	}
	if !st.due {
		st.due = true
		time.AfterFunc(writeEvery, func() { s.Notice(session.Notice{Session: id, Kind: noticeWritten}) })
	}
}

// written tells what there is now of the message id's agent is writing.
func (s *Service) written(id, origin string) {
	st := s.sayingOf(id)
	st.due = false
	if st.seq == 0 {
		return
	}
	m, ok := s.log.Get(id, st.seq)
	if !ok {
		return
	}
	m.Text, m.D.Writing = st.text.String(), true
	st.told = time.Now()
	s.tellLive("message-updated", m, true, origin)
}

// say: id's agent, heard live, said text, whole: the message it was writing is that, or (an
// agent that says its words whole) a message is made of it now. It is held as hear holds one:
// what the agent does next tells whether it was its reply; and what else its record has that
// the channel has not (words typed in its terminal) is told.
func (s *Service) say(id, text, origin string) {
	st := s.sayingOf(id)
	var m channel.Message
	if st.seq != 0 && st.whole {
		// Taken for the one its record had first: it is, if its words are these.
		if got, ok := s.log.Get(id, st.seq); !ok || !channel.Same(got.Text, text) {
			st.seq, st.whole = 0, false
		}
	}
	switch {
	case st.seq != 0 && st.whole:
		m, _ = s.log.Get(id, st.seq)
	case st.seq != 0:
		got, ok := s.log.Wrote(id, st.seq, text)
		if !ok {
			st.seq = 0
			st.text.Reset()
			return
		}
		m = got
		s.tellLive("message-updated", m, false, origin)
	default:
		if strings.TrimSpace(text) == "" {
			return
		}
		st.from, st.hasFrom = s.endOf(id), true
		pre := st.pre
		got, _, err := s.log.Begin(id, text, false, s.heardOf(id), pre)
		if err != nil || got.Seq == 0 {
			s.logf("satori: channel of %s: %v", id, err)
			return
		}
		m = got
		s.settle(id, st.carrier, origin)
		s.begun(id, pre, m, origin)
	}
	st.seq, st.carrier, st.last, st.whole = 0, m.Seq, text, false
	st.text.Reset()
	s.flush(id, "progress", origin)
	others, err := s.log.Sync(id)
	if err != nil {
		s.logf("satori: channel of %s: %v", id, err)
	}
	for _, o := range others {
		kind := "progress"
		if o.Kind == channel.KindUser {
			kind = "user"
		}
		s.tell(o, kind, origin)
	}
	if cur, ok := s.log.Get(id, m.Seq); ok {
		m = cur // found in its record meanwhile
	}
	s.mu.Lock()
	s.held[id] = m
	s.heard[id] = m.Seq
	s.mu.Unlock()
}

// heardLive: what id's agent just said is held (hear): one not written before the eyes of
// those who take messages live (an agent that says its words whole) is told them now, and it
// carries the work from here.
func (s *Service) heardLive(id, origin string) {
	s.mu.Lock()
	held, ok := s.held[id]
	s.mu.Unlock()
	if !ok || held.Seq == 0 {
		return
	}
	st := s.sayingOf(id)
	if st.carrier == held.Seq {
		return
	}
	s.settle(id, st.carrier, origin)
	st.carrier = held.Seq
	st.from, st.hasFrom = s.endOf(id), true
	s.tellLive("message-created", held, false, origin)
}

// step: id's agent calls tool.
func (s *Service) step(id, tool, origin string) {
	if s.log == nil {
		return
	}
	st := s.sayingOf(id)
	now := time.Now().UnixMilli()
	if !st.hasFrom {
		st.from, st.hasFrom = s.toolFrom(id, tool), true
	}
	if st.carrier == 0 && st.pre != 0 {
		st.carrier, st.pre = st.pre, 0
	}
	if st.carrier == 0 {
		m, err := s.log.BeginWork(id, channel.Work{Steps: 1, Tool: tool, Running: true, At: now, From: st.from, Agents: sendsAgent(tool)})
		if err != nil || m.Seq == 0 {
			s.logf("satori: channel of %s: %v", id, err)
			return
		}
		st.carrier = m.Seq
		s.tellLive("message-created", m, false, origin)
		return
	}
	m, ok := s.log.SetWork(id, st.carrier, func(w *channel.Work) {
		if w.Steps == 0 {
			w.At, w.From = now, st.from
		}
		w.Steps++
		w.Agents += sendsAgent(tool)
		w.Tool, w.Running, w.Ms, w.To = tool, true, 0, 0
	})
	if ok {
		s.tellLive("message-updated", m, true, origin)
	}
}

// rest: id's agent is at nothing (its turn ended, was cut short, or another begins): what it
// was writing is as far as it got, its work done.
func (s *Service) rest(id, origin string) {
	if s.log == nil {
		return
	}
	s.mu.Lock()
	st := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	if st == nil {
		return
	}
	if st.seq != 0 && !st.whole {
		if m, ok := s.log.Wrote(id, st.seq, st.text.String()); ok {
			s.tellLive("message-updated", m, false, origin)
		}
	}
	s.settle(id, st.carrier, origin)
	if st.pre != 0 {
		s.gone(id, st.pre, origin)
	}
}

// greet: id's agent begins a turn heard live: a message of its at once, of no words yet, that
// says it is at it (kumo, 2026-11-24: nothing told a person their words were taken till the
// agent wrote its first). What it first says or does is that message's.
func (s *Service) greet(id, origin string) {
	if s.log == nil || !s.log.Listening(id) {
		return
	}
	st := s.sayingOf(id)
	st.from, st.hasFrom = s.endOf(id), true
	m, err := s.log.BeginWork(id, channel.Work{Running: true, At: time.Now().UnixMilli(), From: st.from})
	if err != nil || m.Seq == 0 {
		return
	}
	st.pre = m.Seq
	s.tellLive("message-created", m, false, origin)
}

// regreet tells the message made as id's turn began once more: who hears of it (where the agent
// was called) may know only now where that is.
func (s *Service) regreet(id, origin string) {
	if s.log == nil {
		return
	}
	if st := s.sayingOf(id); st.pre != 0 {
		if m, ok := s.log.Get(id, st.pre); ok {
			s.tellLive("message-updated", m, true, origin)
		}
	}
}

// begun: m is the message id's agent begins to say: the one made as its turn began (pre), now
// with words, or another, and then that one is not needed.
func (s *Service) begun(id string, pre int64, m channel.Message, origin string) {
	st := s.sayingOf(id)
	st.pre = 0
	if pre != 0 && m.Seq == pre {
		s.tellLive("message-updated", m, false, origin)
		return
	}
	if pre != 0 {
		s.gone(id, pre, origin)
	}
	s.tellLive("message-created", m, false, origin)
}

// gone takes message seq of id's channel away, one made as a turn began that came to nothing.
func (s *Service) gone(id string, seq int64, origin string) {
	m, ok := s.log.Get(id, seq)
	if !ok {
		return
	}
	s.log.Forget(id, seq)
	s.tellGone(m, origin)
	if s.onLiveGone != nil {
		s.onLiveGone(m)
	}
}

// tellGone tells those who take messages live that m is no more.
func (s *Service) tellGone(m channel.Message, origin string) {
	st, err := s.b.Session(m.Channel)
	if err != nil {
		return
	}
	msg := Message{ID: strconv.FormatInt(m.Seq, 10), User: s.authorOf(m, nil), CreatedAt: m.At, Data: logData(m)}
	s.emitTo(toLive, false, st.Session, "", Event{Type: "message-deleted", Message: &msg, User: msg.User}, nil, logData(m).Kind, origin)
}

// DropTwin takes a twin (Twin) away with the message it was of.
func (s *Service) DropTwin(ch string, seq int64) {
	if m, ok := s.log.Get(ch, seq); ok {
		s.log.Forget(ch, seq)
		s.tellGone(m, "")
	}
}

// heardOf is the number of the last message heard from id's agent.
func (s *Service) heardOf(id string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.heard[id]
}

// sendsAgent is 1 where a call of tool sends a subagent off (Claude's Agent, Task before it).
func sendsAgent(tool string) int {
	if tool == "Agent" || tool == "Task" {
		return 1
	}
	return 0
}
