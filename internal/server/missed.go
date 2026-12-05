package server

import (
	"context"
	"strings"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/store"
)

// A turn that ended while no daemon listened (kumo, 2026-11-25: an update as an agent wrote its
// last words): the output it was read from is replayed into the record with no notice, so its
// end closed no call and its last words were written nowhere. The agent had answered; the
// channel it was called in never had it.
//
// Once the sessions are taken up, each one at rest that still has a call from before this process
// (route.Router.Olds) has the last thing its record has it say since it was called said there as
// its reply, unless the channel has those words of it already, and the call closed.

// missedAfter is how long after it starts the daemon looks for them: the sessions taken up, what
// they wrote meanwhile read.
var missedAfter = 10 * time.Second

func (s *Server) missedLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(missedAfter):
	}
	s.settleMissed()
}

func (s *Server) settleMissed() {
	for _, id := range s.route.Olds() {
		st, err := s.ss.State(id)
		// At work still: its turn goes on, and writes its words where it was called as it writes
		// them. Waiting on an ask it raised too: its turn is not over, the person's answer goes on
		// with it, and its end closes the call (it was told 「无回复」 with its question open, and
		// the reply after the answer said nowhere).
		if err != nil || st.Status == api.StatusRunning || st.Status == api.StatusCompacting || st.Status == api.StatusStarting ||
			st.Status == api.StatusWaiting || len(st.Asks) > 0 {
			continue
		}
		// Held for tasks that are over: as any call whose turn ended meanwhile. With one running
		// still, it stays held for the turn that reports it.
		s.route.Stale(id, s.tasksOf(id))
		s.answers.add(id, func() { s.missed(id) })
	}
}

// missed says session id's missed reply where it was called, and closes its old calls; in its
// turn of answers.
func (s *Server) missed(id string) {
	unlock := s.chain.lock(id)
	c, ok := s.route.Missed(id)
	unlock()
	if ok && c.Ir == "" && s.ch.In(c.Channel, id) {
		if text, to, ok := s.lastSaidSince(id, c.Line); ok && !s.saidThere(c.Channel, id, text) {
			s.logf("server: channel %s: %s's reply to #%d, written while nobody listened, said now", c.Channel, id, c.Seq)
			from := s.route.Spoke(id, "", c.Channel, to)
			// As a reply heard live is (routeSaid): said there, given to whom it names. Queued
			// after this, before the calls close.
			s.sat.Said(c.Channel, id, text, "", channel.Data{Final: true, From: from, To: to})
		}
	}
	s.answers.add(id, func() {
		unlock := s.chain.lock(id)
		over := s.route.CloseOld(id)
		unlock()
		s.closeCalls(id, over)
	})
}

// lastSaidSince is the last words session's agent wrote in its record from line from on, whole,
// and how far the record goes now.
func (s *Server) lastSaidSince(session string, from int64) (text string, to int64, ok bool) {
	off := from
	for {
		p, err := s.ss.Messages(session, -1, off)
		if err != nil {
			return "", 0, false
		}
		for _, b := range p.Blocks {
			if b.Kind != api.BlockKindAssistant || strings.TrimSpace(b.Text) == "" {
				continue
			}
			text, ok = b.Text, true
			if b.Length > len([]rune(b.Text)) {
				if full, err := s.ss.Full(session, b.At); err == nil {
					text = full
				}
			}
		}
		to = max(to, p.End)
		if p.End <= off || len(p.Blocks) == 0 {
			return text, to, ok
		}
		off = p.End
	}
}

// saidThere: channel ch has text as words of session's agent among its latest.
func (s *Server) saidThere(ch, session, text string) bool {
	rows, err := s.ch.List(ch, 0, -1, 30)
	if err != nil {
		return true // not known: not said twice
	}
	me := store.AgentMember(session)
	for _, m := range rows {
		if !m.Gone && m.Kind == channel.KindSaid && m.Author == me && channel.Same(m.Text, text) {
			return true
		}
	}
	return false
}
