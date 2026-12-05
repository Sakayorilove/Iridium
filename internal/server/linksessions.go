package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/coder/websocket"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/gate"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/revive"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/sessions"
	"github.com/kumoSleeping/iridium/internal/version"
)

// The sessions of agents another Iridium runs, and those this one runs for another
// (internal/sessions, docs/link.md "会话接口").

// wireSessions makes s.ss: this Iridium's own sessions, and those of the Iridiums connected
// (s.far says which); their states and drafts go to this one's pages as its own do.
func (s *Server) wireSessions() {
	local := localSessions{Manager: s.m, s: s}
	s.far = sessions.NewRouter(local)
	s.far.OnRemote = func(rm *sessions.Remote) {
		rm.Here = s.farHere
		rm.OnState = func(key string, v json.RawMessage) {
			s.hub.Set(key, v)
			var st api.SessionState
			if strings.HasPrefix(key, "session:") && json.Unmarshal(v, &st) == nil && st.ID != "" {
				s.keepFarState(st)
			}
		}
		rm.OnDraft = func(d api.DraftEvent) {
			switch {
			case d.Done:
				s.hub.Seal(d.Session, d.Proc, d.N)
			case d.Tool != nil:
				s.hub.DraftTool(d.Session, d.Proc, d.N, d.Tool.ID, d.Tool.Name, d.Text)
			default:
				s.hub.Draft(d.Session, d.Proc, d.N, d.Text)
			}
		}
	}
	s.ss = s.far
	s.feed = sessions.NewFeed(local)
	// A page asking for one first: made by where it is.
	provide := s.hub.Provide
	s.hub.Provide = func(key string) (any, bool) {
		if id, ok := strings.CutPrefix(key, "session:"); ok && s.far.Far(id) != "" {
			st, err := s.ss.State(id)
			return st, err == nil
		}
		if provide == nil {
			return nil, false
		}
		return provide(key)
	}
}

// linkSessions is GET /v1/internal/link/sessions: another Iridium (A) that runs sessions for
// this one, by its own TOKEN alone, serving its calls of them till it hangs up.
func (s *Server) linkSessions(w http.ResponseWriter, r *http.Request) {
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
	rm := s.far.Remote(c.App)
	if err := rm.Attach(r.Context(), &sessions.WS{C: ws}); err != nil && r.Context().Err() == nil {
		s.logf("server: sessions of app %s: %v", c.App, err)
	}
}

// ServeSessions serves link l's Iridium (B) its calls of the sessions this one runs for it.
func (x linkLocal) ServeSessions(ctx context.Context, l serverlink.Link, c sessions.Conn) error {
	s := x.s
	return sessions.Serve(ctx, c, localSessions{Manager: s.m, s: s}, s.feed, s.hub, linkPeer{s: s, l: l}, version.Version, s.logf)
}

// linkPeer is B as this Iridium serves it (sessions.Peer).
type linkPeer struct {
	s *Server
	l serverlink.Link
}

// whose is how the sessions run for B are kept (session.DrivenKey: "<whose>/<B's ID for
// it>"): B as an app here, or the link where B is none (it shares nothing back).
func (p linkPeer) whose() string {
	if p.l.App != "" {
		return p.l.App
	}
	return "link:" + p.l.ID
}

// Owns: session id is run for B.
func (p linkPeer) Owns(id string) bool {
	return strings.HasPrefix(p.s.st.Kept(session.DrivenKey+id), p.whose()+"/")
}

func (p linkPeer) From() string { return "link" }

// Open makes a session of what B is shared as o.Login, in no channel here, or finds again the
// one it asks to carry on: one driven for it before (by B's own ID for it, before 0.2.108), or
// one that ran at this computer's executor for it (revive).
func (p linkPeer) Open(ctx context.Context, o sessions.Open) (string, error) {
	s, app := p.s, p.whose()
	off, ok := p.l.Offer(o.Login)
	if !ok {
		return "", fmt.Errorf("%w: %s is not shared", session.ErrBadRequest, o.Login)
	}
	here := ""
	if o.Resume != "" {
		switch {
		case p.Owns(o.Resume):
			here = o.Resume
		case s.st.Kept(drivesKey(app, o.Resume)) != "":
			here = s.st.Kept(drivesKey(app, o.Resume))
		case revive.RanFor(p.l.URL, o.Resume):
			if h, ok := s.reviveDrive(app, o.Resume, off, serverlink.Open{Resume: o.Resume}); ok {
				here = h
			}
		}
		if here != "" {
			if _, err := s.ss.State(here); err != nil {
				here = ""
			}
		}
	}
	if here == "" {
		host := caller{Identity: gate.HostIdentity}
		id, err := s.create(ctx, host, api.NewSession{Agent: api.Agent(off.Agent), Role: off.Role, Cwd: off.Cwd, ForChannel: true})
		if id == "" {
			return "", err
		}
		if err != nil {
			s.logf("server: session %s run for app %s: %v", id, app, err)
		}
		here = id
		if err := s.st.Keep(session.DrivenKey+here, app+"/"+here); err != nil {
			return "", err
		}
		s.m.Refresh([]string{here})
		if name := o.Channel; name != "" {
			if err := s.patch(ctx, here, api.SessionPatch{Name: &name}); err != nil {
				s.logf("server: session %s run for app %s: its name: %v", here, app, err)
			}
		}
		s.logf("server: session %s here runs for app %s", here, app)
	}
	s.setAsB(ctx, here, serverlink.Open{Model: o.Model, Effort: o.Effort})
	return here, nil
}

// Close: B has done with session id: its agent stops; the session stays, B's no more.
func (p linkPeer) Close(ctx context.Context, id string) error {
	if err := p.s.ss.Stop(ctx, id); err != nil && !errors.Is(err, session.ErrNotLive) {
		return err
	}
	return p.s.st.Keep(session.DrivenKey+id, "")
}

var _ sessions.Peer = linkPeer{}
var _ serverlink.SessionsServer = linkLocal{}
