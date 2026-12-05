package link

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/agent/wire"
)

// Agents of this Iridium driven for another's channels, without forwarding (docs/link.md
// "无转发"): the other Iridium (B) has the session, a member of its channel; this one (A) runs
// the real agent and carries its events there and what it is told back, over one connection per
// link, a Frame each way.

// Frame is one message of that connection, of session S (B's session's ID).
type Frame struct {
	S string `json:"s"`
	// Open (B to A): B's session starts or comes back. Opened (A to B): it runs, or Err why not.
	Open   *Open  `json:"open,omitempty"`
	Opened bool   `json:"opened,omitempty"`
	Err    string `json:"err,omitempty"`
	// Line: a wire line: an event (A to B), a command (B to A).
	Line json.RawMessage `json:"line,omitempty"`
	// Close (B to A): B's session's process ended: the agent here is stopped. (A to B): it
	// ended here.
	Close bool `json:"close,omitempty"`
}

// Open says what B's session is of: the login shared with B, and the channel's name and the
// agent's nick there, for A's own list.
type Open struct {
	Login   string `json:"login"`
	Channel string `json:"channel,omitempty"`
	Nick    string `json:"nick,omitempty"`
}

// Driven is what this Iridium does for a session of B's: its own session behind it.
type Driven interface {
	// Drive starts, or finds again, this Iridium's session for B's session (app: B here; id: B's
	// session's ID) of offer o, in no channel here: its ID here.
	Drive(ctx context.Context, app, id string, o Offer, open Open) (string, error)
	// Watch tells f each event of session here's agent, live, till the func it returns is called.
	Watch(here string, f func(agent.Event)) (stop func())
	// Tell gives the agent of session here what B's session was told, as user (the one whose
	// turn it is at B, "" none) of app may here.
	Tell(ctx context.Context, app, here string, c wire.Command) error
	// Rest stops the agent of session here: B's session's process ended.
	Rest(ctx context.Context, here string) error
}

// Conn is the connection's two ends as Serve uses them: frames read one at a time, written from
// any goroutine.
type Conn interface {
	Read(ctx context.Context) (Frame, error)
	Write(ctx context.Context, f Frame) error
}

// Serve is A's side of the connection for link l (B as app here) till it ends or ctx does:
// B's sessions opened are driven, their events sent, what they are told given.
func Serve(ctx context.Context, c Conn, l Link, d Driven, logf func(string, ...any)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	type run struct {
		here string
		stop func()
	}
	runs := map[string]*run{}
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range runs {
			r.stop() // the connection gone: the agents work on; B opens them again
		}
	}()
	for {
		f, err := c.Read(ctx)
		if err != nil {
			return err
		}
		mu.Lock()
		r := runs[f.S]
		mu.Unlock()
		switch {
		case f.Open != nil:
			if r != nil {
				r.stop()
			}
			o, ok := l.offer(f.Open.Login)
			if !ok {
				_ = c.Write(ctx, Frame{S: f.S, Err: "not shared: " + f.Open.Login})
				continue
			}
			here, err := d.Drive(ctx, l.App, f.S, o, *f.Open)
			if err != nil {
				_ = c.Write(ctx, Frame{S: f.S, Err: err.Error()})
				continue
			}
			s := f.S
			stop := d.Watch(here, func(e agent.Event) {
				b, err := wire.Event(e)
				if err != nil {
					logf("link %s: %v", l.ID, err)
					return
				}
				if err := c.Write(ctx, Frame{S: s, Line: b}); err != nil {
					cancel()
				}
			})
			mu.Lock()
			runs[s] = &run{here: here, stop: stop}
			mu.Unlock()
			_ = c.Write(ctx, Frame{S: s, Opened: true})
		case r == nil:
			_ = c.Write(ctx, Frame{S: f.S, Err: "not open"})
		case f.Close:
			r.stop()
			mu.Lock()
			delete(runs, f.S)
			mu.Unlock()
			if err := d.Rest(ctx, r.here); err != nil {
				logf("link %s: stopping %s: %v", l.ID, r.here, err)
			}
		case len(f.Line) > 0:
			cmd, err := wire.ReadCommand(f.Line)
			if err == nil {
				err = d.Tell(ctx, l.App, r.here, cmd)
			}
			if err != nil {
				logf("link %s: telling %s: %v", l.ID, r.here, err)
			}
		}
	}
}
