// Package far drives an agent that another Iridium runs (docs/link.md "无转发"): the session is
// this Iridium's, a member of its channel as any agent is; its process here is `iridium
// link-agent`, which carries lines (package wire) between the session and the Iridium that
// drives the real agent. What is fed is that agent's events as they were emitted there; what is
// sent is told to it there.
package far

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/agent/wire"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/hold"
)

// Options are what a Driver is made with.
type Options struct {
	Emit func(agent.Event)
	Logf func(string, ...any)
}

// Driver is agent.Driver for a session whose agent another Iridium runs.
type Driver struct {
	o Options

	mu    sync.Mutex
	w     agent.Writer
	state agent.State
}

// New makes a Driver.
func New(o Options) *Driver {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	return &Driver{o: o, state: agent.State("idle")}
}

// Socket is the daemon's socket, which link-agent dials: set once by the daemon as it starts.
var Socket string

// ErrDetached: nothing carries the session's lines now.
var ErrDetached = errors.New("the Iridium that runs this agent is not connected")

// Spawn is the process that carries the session's lines: this binary as link-agent. Which
// Iridium and what of it the session is of, the daemon knows by the session's id.
func (d *Driver) Spawn(o agent.SpawnOptions) (hold.Spec, error) {
	self, err := os.Executable()
	if err != nil {
		return hold.Spec{}, err
	}
	env := o.Env
	if Socket != "" {
		env = agent.SetEnv(env, "IRIDIUM_SOCKET", Socket)
	}
	// Its folder is the agent's there; this process only needs one that is here.
	cwd := o.Cwd
	if fi, err := os.Stat(cwd); cwd == "" || err != nil || !fi.IsDir() {
		cwd = os.TempDir()
	}
	return hold.Spec{Argv: []string{self, "link-agent", o.Session}, Env: env, Cwd: cwd}, nil
}

func (d *Driver) Attach(w agent.Writer, proc int) {
	d.mu.Lock()
	d.w = w
	d.mu.Unlock()
}

func (d *Driver) Detach() {
	d.mu.Lock()
	d.w = nil
	d.mu.Unlock()
}

// Feed is an event of the real agent, as its Iridium emitted it: emitted here the same.
func (d *Driver) Feed(line []byte, replay bool) {
	e, err := wire.ReadEvent(line)
	if err != nil {
		d.o.Logf("far: a line that is no event: %v", err)
		return
	}
	if s, ok := e.(agent.StateChange); ok {
		d.mu.Lock()
		d.state = s.State
		d.mu.Unlock()
	}
	d.o.Emit(e)
}

func (d *Driver) tell(c wire.Command) error {
	b, err := c.Line()
	if err != nil {
		return err
	}
	d.mu.Lock()
	w := d.w
	d.mu.Unlock()
	if w == nil {
		return ErrDetached
	}
	return w(b)
}

func (d *Driver) Send(ctx context.Context, m agent.Message) error {
	return d.tell(wire.Command{Send: &wire.Send{ID: m.ID, Text: m.Text.String(), Human: m.Human, Images: m.Images}})
}
func (d *Driver) Interrupt(ctx context.Context) error { return d.tell(wire.Command{Interrupt: true}) }
func (d *Driver) Answer(ctx context.Context, a api.Answer) error {
	return d.tell(wire.Command{Answer: &a})
}

// SetModel, SetEffort: set there, by its Iridium, as for its own (kumo, 2026-12-05). How it is
// approved is that Iridium's alone: its approval mode is not set from here.
func (d *Driver) SetModel(ctx context.Context, model string) error {
	if model == "default" {
		model = ""
	}
	return d.tell(wire.Command{Model: &model})
}
func (d *Driver) SetEffort(ctx context.Context, level string) error {
	return d.tell(wire.Command{Effort: &level})
}
func (d *Driver) SetMode(ctx context.Context, mode string) error {
	return errors.New("its approval mode is set at the Iridium that runs it")
}

// Context, Quota: its own Iridium's to say; what comes with its events (TurnUsage, QuotaHit) is
// all that is known here.
func (d *Driver) Context(ctx context.Context) (*api.Context, error) {
	return nil, errors.New("its context is told at the Iridium that runs it")
}
func (d *Driver) Quota(ctx context.Context) (*agent.Usage, error) { return &agent.Usage{}, nil }
func (d *Driver) State() agent.State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}
