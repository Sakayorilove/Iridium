package server

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/session"
)

// carryRecord is A's side of the record cache (docs/link.md "记录缓存"): session here's events
// for B, in order from one goroutine, each after what its record grew by (agent.RecordLines,
// masked with this Iridium's secrets: B knows none of them). It carries on from where open says
// B's cache ends if the record's start is what B has, else from the start.
func (s *Server) carryRecord(here string, open serverlink.Open, f func(agent.Event)) (stop func()) {
	mask := func(b []byte) []byte {
		if m := s.jsonMask(); m != nil {
			return m.Mask(b)
		}
		return b
	}
	offered := func() agent.Event {
		st, err := s.ss.State(here)
		if err != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		e := agent.Offered{Kind: st.Agent}
		if ms, _, err := s.m.ProbeModels(ctx, st.Agent, true); err == nil {
			e.Models = agentModels(ms)
		} else if len(st.Models) > 0 {
			e.Models = agentModels(st.Models)
		}
		return e
	}
	return carry(s.m, mask, s.logf, here, open, f, offered)
}

func agentModels(ms []api.Model) []agent.Model {
	out := make([]agent.Model, 0, len(ms))
	for _, m := range ms {
		out = append(out, agent.Model{Value: m.Value, Name: m.Name, Description: m.Description, Resolved: m.Resolved, Efforts: slices.Clone(m.Efforts), NoEffort: m.NoEffort, EffortNames: maps.Clone(m.EffortNames), Group: m.Group, Default: m.Default})
	}
	return out
}

// recordSource is what carry reads of a session: session.Manager's.
type recordSource interface {
	RecordFrom(id string, at int64, max int) ([]byte, api.Agent, string, int64, error)
	RecordHead(id string, n int64) (string, int64, error)
	Tap(id string, f func(agent.Event)) (stop func())
	TapRecord(id string, f func()) (stop func())
}

// carry is carryRecord's work; offered, if any, says what the agent is (agent.Offered).
func carry(m recordSource, mask func([]byte) []byte, logf func(string, ...any), here string, open serverlink.Open, f func(agent.Event), offered func() agent.Event) (stop func()) {
	c := &carrier{m: m, mask: mask, logf: logf, here: here, out: f, offered: offered, wake: make(chan struct{}, 1), done: make(chan struct{})}
	if open.Have > 0 && open.Head != "" {
		if head, size, err := m.RecordHead(here, open.Have); err == nil && head == open.Head && size >= open.Have {
			c.sent = open.Have
		}
	}
	c.reset = c.sent == 0
	stopTap := m.Tap(here, c.event)
	stopGrew := m.TapRecord(here, c.poke)
	go c.run()
	c.poke() // what B has not got yet
	return func() {
		stopTap()
		stopGrew()
		c.once.Do(func() { close(c.done) })
	}
}

// recordChunk is about how much of a record one RecordLines carries.
const recordChunk = 1 << 20

type carrier struct {
	m    recordSource
	mask func([]byte) []byte
	logf func(string, ...any)
	here string
	out  func(agent.Event)
	// offered: what it is (agent.Offered), sent once as soon as it is known; nil none.
	offered func() agent.Event

	mu     sync.Mutex
	events []agent.Event // to go out, in order, each after the record so far
	sent   int64         // where in the record what went out ends
	reset  bool          // the next lines begin B's cache again
	wake   chan struct{}
	done   chan struct{}
	once   sync.Once
}

func (c *carrier) event(e agent.Event) {
	c.mu.Lock()
	c.events = append(c.events, e)
	c.mu.Unlock()
	c.poke()
}

func (c *carrier) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *carrier) run() {
	if c.offered != nil {
		// Its models may take a while to be asked: the rest goes meanwhile.
		go func() {
			if e := c.offered(); e != nil {
				c.event(e)
			}
		}()
	}
	for {
		select {
		case <-c.done:
			return
		case <-c.wake:
		}
		c.mu.Lock()
		evs := c.events
		c.events = nil
		c.mu.Unlock()
		c.flush()
		for _, e := range evs {
			c.out(e)
		}
	}
}

// flush sends what the record has past sent, whole lines, a chunk at a time.
func (c *carrier) flush() {
	for {
		select {
		case <-c.done:
			return
		default:
		}
		b, kind, head, _, err := c.m.RecordFrom(c.here, c.sent, recordChunk)
		if err != nil {
			if !errors.Is(err, session.ErrNotFound) {
				c.logf("server: record of %s for a link: %v", c.here, err)
			}
			return
		}
		if len(b) == 0 {
			return
		}
		c.out(agent.RecordLines{At: c.sent, Len: int64(len(b)), Head: head, Data: string(c.mask(b)), Reset: c.reset, Kind: kind})
		c.sent += int64(len(b))
		c.reset = false
	}
}
