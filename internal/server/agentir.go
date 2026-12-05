package server

import (
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/kumoSleeping/iridium/internal/gate"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/sessions"
)

// An agent's ir goes to the Iridium its turn's call came from (docs/route.md "接缝"): this one,
// or, for a session this one runs for another (B) in a turn B called, B, through the link to it.
// B says it takes it (sessions.TakesIr); one before 0.2.111 does not, and its agents' ir stays
// here as before.

// irAt is where an agent's ir goes when its turn's call is another Iridium's (route.Call.Ir).
type irAt interface {
	// Serve serves r at Iridium ir (a link's ID here) as the agent of session (its ID here).
	// False: that Iridium takes none (before 0.2.111, or not linked now); nothing written.
	Serve(w http.ResponseWriter, r *http.Request, ir, session string) bool
}

// linkIr is irAt over the links: B's answer, sent on with this Iridium's TOKEN for B.
type linkIr struct {
	s *Server
	// takes: by link ID, B takes its agents' ir (its hello, linkPeer.Greeted).
	takes *sync.Map
}

func (x linkIr) Serve(w http.ResponseWriter, r *http.Request, ir, id string) bool {
	if t, _ := x.takes.Load(ir); t != true || x.s.links == nil {
		return false
	}
	// B's ID for it: "<whose>/<B's ID>" (session.DrivenKey).
	_, there, ok := strings.Cut(x.s.st.Kept(session.DrivenKey+id), "/")
	if !ok || there == "" {
		return false
	}
	return x.s.links.Forward(w, r, ir, there)
}

// Greeted: B's hello, what it takes of this Iridium (sessions.Peer).
func (p linkPeer) Greeted(h sessions.Hello) {
	if x, ok := p.s.ir.(linkIr); ok {
		x.takes.Store(p.l.ID, slices.Contains(h.Takes, sessions.TakesIr))
	}
}

// toCaller serves r where its agent's turn was called (irAt), when that is another Iridium:
// a Satori call of an agent's ir (or one about itself: callerSelf), in a turn of a call from
// there. False: served here.
func (s *Server) toCaller(w http.ResponseWriter, r *http.Request) bool {
	c, ok := r.Context().Value(callerKey{}).(caller)
	if !ok || c.session == "" || !c.byAgent() || s.ir == nil {
		return false
	}
	call, ok := s.route.Working(c.session)
	if !ok || call.Ir == "" {
		return false
	}
	return s.ir.Serve(w, r, call.Ir, c.session)
}

// callerSelf: r is one of Iridium's own routes an agent's ir asks of itself in the channels it is
// in, sent on with its Satori calls (toCaller): GET internal/self, POST
// internal/sessions/<id>/interrupt (the ids, the nicks, the channel's prompt gave it are that
// Iridium's). Not PATCH internal/self: its nick and its card are this Iridium's, which runs it
// (docs/link.md); the other shows what this one gives.
func callerSelf(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/v1/internal/")
	if !ok {
		return false
	}
	if rest == "self" {
		return r.Method == http.MethodGet
	}
	id, ok := strings.CutPrefix(rest, "sessions/")
	id, ok2 := strings.CutSuffix(id, "/interrupt")
	return ok && ok2 && id != "" && !strings.Contains(id, "/") && r.Method == http.MethodPost
}

// linkAgent is the caller of a request another Iridium (A) sent on for the agent of session id,
// one A runs for this one (irAt at A): A's own TOKEN (id, a linked Iridium's app), and the
// session one this one keeps as that app's. As that app, for that agent: what it may do is
// that session's, a member of the channels it is in.
func (s *Server) linkAgent(id gate.Identity, sid string) (caller, bool) {
	info, ok := s.gate().Endpoint(id.App)
	if !ok || info.Kind != gate.KindChannel || info.Type != linkAppType {
		return caller{}, false
	}
	if r, ok := s.farOf(sid); !ok || r.App != id.App {
		return caller{}, false
	}
	id.Session = sid
	return caller{Identity: id, agent: true, session: sid}, true
}
