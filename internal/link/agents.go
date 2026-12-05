package link

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/agent/wire"
	"github.com/kumoSleeping/iridium/internal/machineid"
	"github.com/kumoSleeping/iridium/internal/revive"
)

// Agents of this Iridium driven for another's channels, without forwarding (docs/link.md
// "无转发"): the other Iridium (B) has the session, a member of its channel; this one (A) runs
// the real agent and carries its events there and what it is told back, over one connection per
// link, a Frame each way.

// Frame is one message of that connection, of session S (B's session's ID).
type Frame struct {
	S string `json:"s"`
	// Open (B to A): B's session starts or comes back. Opened (A to B): it runs, or Err why not.
	Open   *Open `json:"open,omitempty"`
	Opened bool  `json:"opened,omitempty"`
	// Model (with Opened): the model the agent runs, as A names it ("" not known yet).
	Model string `json:"model,omitempty"`
	Err   string `json:"err,omitempty"`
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
	// Have, Head: how far B's cache of the agent's record goes, and that record's head as B has
	// it (agent.RecordLines): A carries on from there, or from the start if its record's head
	// differs.
	Have int64  `json:"have,omitempty"`
	Head string `json:"head,omitempty"`
	// Resume (revive): B's session is the one of this ID here, which ran at this computer's
	// executor for B; A carries it on if it did (revive.RanFor), else makes one as for no Resume.
	Resume string `json:"resume,omitempty"`
	// Model, Effort: what is set for it at B ("" the agent's own): A sets them as it opens.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// Driven is what this Iridium does for a session of B's: its own session behind it.
type Driven interface {
	// Drive starts, or finds again, this Iridium's session for B's session (app: B here; id: B's
	// session's ID) of offer o, in no channel here: its ID here.
	Drive(ctx context.Context, app, id string, o Offer, open Open) (string, error)
	// Watch tells f each event of session here's agent, live, till the func it returns is called;
	// before each, and as its record grows, what the record grew by (agent.RecordLines), from
	// where open says B's cache of it ends. f is called from one goroutine at a time, in order.
	Watch(here string, open Open, f func(agent.Event)) (stop func())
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
			if f.Open.Resume != "" && !revive.RanFor(l.URL, f.Open.Resume) { // revive
				f.Open.Resume = ""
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
			stop := d.Watch(here, *f.Open, func(e agent.Event) {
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
			model := ""
			if mo, ok := d.(interface{ Model(here string) string }); ok {
				model = mo.Model(here)
			}
			_ = c.Write(ctx, Frame{S: s, Opened: true, Model: model})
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

// WS is Conn over a WebSocket, a frame a text message.
type WS struct {
	C  *websocket.Conn
	mu sync.Mutex
}

func (w *WS) Read(ctx context.Context) (Frame, error) {
	var f Frame
	_, b, err := w.C.Read(ctx)
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(b, &f)
}

func (w *WS) Write(ctx context.Context, f Frame) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return w.C.Write(ctx, websocket.MessageText, b)
}

// AgentsPath is where A dials B for the connection.
const AgentsPath = "/v1/internal/link/agents"

// drive keeps the connection of link id to B up till ctx ends (the link's stream is down): B's
// sessions of this Iridium's agents are driven over it. A B with no such route (older) is asked
// again now and then.
func (m *Manager) drive(ctx context.Context, id string) {
	d, ok := m.local.(Driven)
	if !ok {
		return
	}
	for wait := time.Second; ctx.Err() == nil; wait = min(wait*2, time.Minute) {
		l, ok := m.get(id)
		if !ok {
			return
		}
		ws, _, err := websocket.Dial(ctx, wsURL(l.URL)+AgentsPath, &websocket.DialOptions{
			HTTPClient: m.hc, HTTPHeader: http.Header{"Authorization": {"Bearer " + l.Token}, revive.MachineHeader: {machineid.Hash()}}})
		if err == nil {
			ws.SetReadLimit(64 << 20)
			wait = time.Second
			err = Serve(ctx, &WS{C: ws}, l, d, m.logf)
			ws.CloseNow()
		}
		if ctx.Err() == nil && err != nil {
			m.logf("link %s: driving agents for B: %v", id, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}
