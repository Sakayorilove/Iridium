package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/agent/wire"
	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/gate"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/revive"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/sessions"
)

// Agents of another Iridium as members of channels here, without forwarding (docs/link.md
// "无转发"). Here (B): such a member is a session of kind agents.Link, whose process
// (`iridium link-agent`) is a pipe to this daemon; the Iridium that runs the agent (A) keeps one
// connection here, and a session's lines go between its pipe and that connection. There (A): the
// same file's linkLocal methods are serverlink.Driven.

// linked is what a session of kind Link is of: the app A is here, the login it shares.
type linked struct {
	App   string `json:"app"`
	Login string `json:"login"`
	// Resume (revive): A's session it is, which ran at A's computer for this Iridium.
	Resume string `json:"resume,omitempty"`
}

func linkedKey(session string) string { return "link:" + session }

func (s *Server) linkedOf(session string) (linked, bool) {
	var l linked
	v := s.st.Kept(linkedKey(session))
	return l, v != "" && json.Unmarshal([]byte(v), &l) == nil && l.App != ""
}

// direct holds A's connections (by app) and the sessions' pipes (by session).
type direct struct {
	mu    sync.Mutex
	conns map[string]*serverlink.WS
	pipes map[string]*pipe
}

type pipe struct {
	app, login string
	ws         *websocket.Conn
	mu         sync.Mutex
}

func (p *pipe) line(ctx context.Context, b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return p.ws.Write(ctx, websocket.MessageText, b)
}

// event writes e to the session as its agent's: what this side has to say of it (not reached).
func (p *pipe) event(ctx context.Context, e agent.Event) {
	if b, err := wire.Event(e); err == nil {
		_ = p.line(ctx, b)
	}
}

// drives: app's Iridium is connected to drive its agents here.
func (d *direct) drives(app string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.conns[app] != nil
}

func (s *Server) directRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/internal/link/agents", s.directAgents) // serverlink.AgentsPath
	mux.HandleFunc("GET "+sessions.Path, s.linkSessions)
	mux.HandleFunc("GET /v1/internal/link/pipe/{session}", s.directPipe)
}

// directAgents is A's connection: another Iridium's own TOKEN only.
func (s *Server) directAgents(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	info, ok := s.gate().Endpoint(c.App)
	if c.agent || c.App == "" || c.Host() || !ok || info.Kind != gate.KindChannel || info.Type != linkAppType {
		forbid(w, errors.New("another Iridium's own TOKEN only"))
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(64 << 20)
	conn := &serverlink.WS{C: ws}
	d, app, ctx := &s.direct, c.App, r.Context()
	d.mu.Lock()
	if d.conns == nil {
		d.conns = map[string]*serverlink.WS{}
	}
	d.conns[app] = conn
	if machine := r.Header.Get(revive.MachineHeader); machine != "" { // revive
		go s.reviveAt(app, machine)
	}
	var open []string
	for id, p := range d.pipes {
		if p.app == app {
			open = append(open, id)
		}
	}
	d.mu.Unlock()
	s.terminalsChanged()
	defer func() {
		d.mu.Lock()
		if d.conns[app] == conn {
			delete(d.conns, app)
		}
		d.mu.Unlock()
		s.terminalsChanged()
	}()
	for _, id := range open {
		s.directOpen(ctx, conn, id)
	}
	for {
		f, err := conn.Read(ctx)
		if err != nil {
			return
		}
		d.mu.Lock()
		p := d.pipes[f.S]
		d.mu.Unlock()
		if p == nil || p.app != app {
			continue
		}
		switch {
		case f.Err != "":
			s.logf("server: link agent %s: %s", f.S, f.Err)
			p.event(ctx, agent.TurnFailed{Why: f.Err})
		case f.Opened && f.Model != "":
			p.event(ctx, agent.Started{Model: f.Model})
		case len(f.Line) > 0:
			if err := p.line(ctx, f.Line); err != nil {
				s.logf("server: link agent %s: %v", f.S, err)
			}
		}
	}
}

// directOpen tells A that session id here is up: what it is of, and where.
func (s *Server) directOpen(ctx context.Context, conn *serverlink.WS, id string) {
	l, ok := s.linkedOf(id)
	if !ok {
		return
	}
	o := serverlink.Open{Login: l.Login, Nick: s.ch.Nick(id)}
	o.Have, o.Head = s.m.FarHave(id)
	o.Resume = l.Resume
	if st, err := s.ss.State(id); err == nil {
		o.Model, o.Effort = st.Pick, st.Effort
	}
	_ = conn.Write(ctx, serverlink.Frame{S: id, Open: &o})
}

// directPipe is a session's process (serverlink.PipeMain), from this computer's socket alone.
func (s *Server) directPipe(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	if !c.socket || !c.Host() || c.agent {
		forbid(w, errors.New("a session's own process only"))
		return
	}
	id, ctx := r.PathValue("session"), r.Context()
	// The session was made a moment ago: what it is of is kept right after.
	l, ok := s.linkedOf(id)
	for i := 0; i < 100 && !ok && ctx.Err() == nil; i++ {
		time.Sleep(100 * time.Millisecond)
		l, ok = s.linkedOf(id)
	}
	if !ok {
		refuse(w, http.StatusNotFound, "not_found", "no such session of another Iridium's agent")
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(64 << 20)
	p := &pipe{app: l.App, login: l.Login, ws: ws}
	d := &s.direct
	d.mu.Lock()
	if d.pipes == nil {
		d.pipes = map[string]*pipe{}
	}
	d.pipes[id] = p
	conn := d.conns[l.App]
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.pipes[id] == p {
			delete(d.pipes, id)
		}
		conn := d.conns[l.App]
		d.mu.Unlock()
		if conn != nil {
			_ = conn.Write(context.WithoutCancel(ctx), serverlink.Frame{S: id, Close: true})
		}
	}()
	if conn != nil {
		s.directOpen(ctx, conn, id)
	}
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		d.mu.Lock()
		conn := d.conns[l.App]
		d.mu.Unlock()
		if conn == nil || conn.Write(ctx, serverlink.Frame{S: id, Line: b}) != nil {
			if cmd, err := wire.ReadCommand(b); err == nil && cmd.Send != nil {
				p.event(ctx, agent.Taken{InputID: cmd.Send.ID, Runs: true})
				p.event(ctx, agent.TurnFailed{Why: "the Iridium that runs this agent is not connected"})
			}
		}
	}
}

// linkMember checks a member asked for as another Iridium's agent: app is one here, connected to
// drive, and shares login.
func (s *Server) linkMember(req api.NewMember) error {
	info, ok := s.gate().Endpoint(req.App)
	if !ok || info.Type != linkAppType {
		return fmt.Errorf("%w: no such Iridium: %q", errBadLink, req.App)
	}
	if !slices.Contains(s.sharesOf(req.App), req.Login) {
		return fmt.Errorf("%w: %s does not share %q", errBadLink, info.Name, req.Login)
	}
	if !s.direct.drives(req.App) {
		return errLinkOld
	}
	return nil
}

var (
	errBadLink = errors.New("bad request")
	errLinkOld = errors.New("that Iridium is not connected, or too old to drive agents here")
)

// There (A): serverlink.Driven.

func drivesKey(app, id string) string { return "drives:" + app + "/" + id }

func (x linkLocal) Drive(ctx context.Context, app, id string, o serverlink.Offer, open serverlink.Open) (string, error) {
	here, err := x.drive(ctx, app, id, o, open)
	if here != "" {
		x.s.setAsB(ctx, here, open)
	}
	return here, err
}

// setAsB sets on session here the model and effort B has set for it: B's to choose (kumo,
// 2026-12-05), as for a session of B's own.
func (s *Server) setAsB(ctx context.Context, here string, open serverlink.Open) {
	st, err := s.ss.State(here)
	if err != nil {
		return
	}
	if open.Model != "" && open.Model != st.Pick {
		if err := s.ss.SetModel(ctx, here, open.Model); err != nil {
			s.logf("server: session %s driven for a link: its model %q: %v", here, open.Model, err)
		}
	}
	if open.Effort != "" && open.Effort != st.Effort {
		if err := s.ss.SetEffort(ctx, here, open.Effort); err != nil {
			s.logf("server: session %s driven for a link: its effort %q: %v", here, open.Effort, err)
		}
	}
}

func (x linkLocal) drive(ctx context.Context, app, id string, o serverlink.Offer, open serverlink.Open) (string, error) {
	s := x.s
	if here := s.st.Kept(drivesKey(app, id)); here != "" {
		if _, err := s.ss.State(here); err == nil {
			return here, nil
		}
	}
	if here, ok := s.reviveDrive(app, id, o, open); ok { // revive
		return here, nil
	}
	host := caller{Identity: gate.HostIdentity}
	here, err := s.create(ctx, host, api.NewSession{Agent: api.Agent(o.Agent), Role: o.Role, Cwd: o.Cwd, ForChannel: true})
	if here == "" {
		return "", err
	}
	if err != nil {
		s.logf("server: session %s driven for a link: %v", here, err)
	}
	if err := s.st.Keep(drivesKey(app, id), here); err != nil {
		return "", err
	}
	if err := s.st.Keep(session.DrivenKey+here, app+"/"+id); err != nil {
		return "", err
	}
	s.m.Refresh([]string{here})
	if name := open.Channel; name != "" {
		if err := s.patch(ctx, here, api.SessionPatch{Name: &name}); err != nil {
			s.logf("server: session %s driven for a link: its name: %v", here, err)
		}
	}
	s.logf("server: session %s here drives %s of app %s", here, id, app)
	return here, nil
}

func (x linkLocal) Watch(here string, open serverlink.Open, f func(agent.Event)) func() {
	return x.s.carryRecord(here, open, f)
}

func (x linkLocal) Tell(ctx context.Context, app, here string, c wire.Command) error {
	s := x.s
	switch {
	case c.Send != nil:
		_, _, err := s.ss.SendAs(ctx, here, c.Send.ID, c.Send.Text, "link", false, c.Send.Images...)
		return err
	case c.Interrupt:
		return s.ss.Interrupt(ctx, here)
	case c.Answer != nil:
		return s.ss.Answer(ctx, here, *c.Answer)
	case c.Model != nil:
		return s.ss.SetModel(ctx, here, *c.Model)
	case c.Effort != nil:
		return s.ss.SetEffort(ctx, here, *c.Effort)
	}
	return nil
}

// Model is the model session here runs, as its name is shown.
func (x linkLocal) Model(here string) string {
	st, err := x.s.ss.State(here)
	if err != nil {
		return ""
	}
	return st.Model
}

func (x linkLocal) Rest(ctx context.Context, here string) error { return x.s.ss.Stop(ctx, here) }

var _ serverlink.Driven = linkLocal{}
var _ = agents.Link
