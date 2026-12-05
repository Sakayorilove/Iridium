package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/kumoSleeping/iridium/internal/satori"
	"github.com/kumoSleeping/iridium/internal/session"
)

// Session ids as the caller writes them (docs/api.md "会话 ID"): whole, or a unique start of
// one. ir passes what it is given (ir api); the server takes it here, for the routes under
// /v1/internal/sessions/ and Satori's channel_id alike.

// fullID: an id this long is taken as it is (the page always sends whole ids).
const fullID = 32

// sessionArg is the session arg names for c: the one whose id it is or starts, else arg as it
// is (the route says it is not there). Two ids starting so: an error.
func (s *Server) sessionArg(ctx context.Context, c caller, arg string) (string, error) {
	if arg == "" || len(arg) >= fullID {
		return arg, nil
	}
	list, err := s.m.List(ctx)
	if err != nil {
		return arg, nil
	}
	var hits []string
	nonGuest := s.nonGuest(c)
	for _, ss := range list {
		if !nonGuest && !s.seenBy(c, ss) {
			continue // what it does not see is not counted for it either
		}
		if ss.ID == arg {
			return arg, nil
		}
		if strings.HasPrefix(ss.ID, arg) {
			hits = append(hits, ss.ID)
		}
	}
	switch len(hits) {
	case 0:
		// An agent naming another of a channel it is in by what calls it (an interrupt; kumo,
		// 2026-11-26: no id to look up first, in a hurry).
		if id := s.peerByNick(c, arg); id != "" {
			return id, nil
		}
		return arg, nil
	case 1:
		return hits[0], nil
	}
	return "", fmt.Errorf("%w: %s is the start of %d sessions' ids; give more of it", session.ErrBadRequest, arg, len(hits))
}

// withSessionArg rewrites /v1/internal/sessions/<arg>/… to the whole id sessionArg gives.
func (s *Server) withSessionArg(r *http.Request) (*http.Request, error) {
	const prefix = "/v1/internal/sessions/"
	rest, ok := strings.CutPrefix(r.URL.Path, prefix)
	if !ok {
		return r, nil
	}
	arg, tail, _ := strings.Cut(rest, "/")
	id, err := s.sessionArg(r.Context(), callerOf(r), arg)
	if err != nil || id == arg {
		return r, err
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path = prefix + id
	if strings.Contains(rest, "/") {
		r2.URL.Path += "/" + tail
	}
	r2.URL.RawPath = ""
	return r2, nil
}

// Resolve: satori.Resolver, an id as sessionArg takes it (a row of the list: a session or a
// channel).
func (b satoriBackend) Resolve(ctx context.Context, c satori.Caller, id string) (string, error) {
	return b.s.sessionArg(ctx, callerAs(c), id)
}

// peerByNick is the session of the agent called nick (an @ before it or not: what calls it in
// a channel, channel.Service.Call: its nick, its name where no other there goes by it) in a
// channel the caller's agent is a member of; "" if none is.
func (s *Server) peerByNick(c caller, nick string) string {
	nick = strings.TrimPrefix(nick, "@")
	if c.session == "" || nick == "" {
		return ""
	}
	for _, ch := range s.ch.Of(c.session) {
		ms, _ := s.ch.Named(ch)
		for _, m := range ms {
			if m.Agent() && m.Session != c.session && strings.EqualFold(m.Call, nick) {
				return m.Session
			}
		}
	}
	return ""
}

// peers: sessions a and b are agents of one channel.
func (s *Server) peers(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	for _, ch := range s.ch.Of(a) {
		if s.ch.In(ch, b) {
			return true
		}
	}
	return false
}
