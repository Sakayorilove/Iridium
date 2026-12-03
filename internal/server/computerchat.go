package server

import (
	"net/http"
	"strings"

	"github.com/kumoSleeping/iridium/internal/gate"
)

// A person's ir at their own computer (kumo, 2026-12-03): the chat (`ir` at a terminal) on a
// computer paired to an Iridium speaks there by that computer's own TOKEN, no other credential.
// A computer that is a person's (api.App.Owner) acts by it as that person, a login of ir_web,
// with that login's rights and nothing more, and only on what the chat uses (chatRoutes): Satori
// (messages, channels, reactions, its event stream) and a few of Iridium's own routes. Not the
// rest (credentials, approvals, invites, settings): the TOKEN lies on that computer's disk, where
// the agents Iridium runs there run too. A computer of nobody's stays its executor's alone.
// Removed, or given to another, its TOKEN acts as no one (its connections end: gate.Identity.Via).

// chatRoutes are the routes a computer's TOKEN may use as its owner.
var chatRoutes = func() *http.ServeMux {
	m := http.NewServeMux()
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, p := range []string{
		"POST /v1/meta",
		"GET /v1/events",
		"GET /v1/internal/me",
		"GET /v1/internal/apps",
		"GET /v1/internal/agents",
		"GET /v1/internal/roles",
		"POST /v1/internal/button",
		"POST /v1/internal/block.list",
		"POST /v1/internal/block.get",
		"POST /v1/internal/block.outline",
		"GET /v1/internal/sessions/{id}",
		"PUT /v1/internal/sessions/{id}/model",
		"PUT /v1/internal/sessions/{id}/effort",
		"PUT /v1/internal/sessions/{id}/mode",
		"POST /v1/internal/sessions/{id}/interrupt",
		"GET /v1/internal/sessions/{id}/files/{ref}",
		"GET /v1/internal/channels/{id}/members",
		"POST /v1/internal/channels/{id}/members",
		"DELETE /v1/internal/channels/{id}/members/{member}",
		"PUT /v1/internal/channels/{id}/people",
	} {
		m.Handle(p, ok)
	}
	return m
}()

// chatRoute: r is the chat's: a Satori method (/v1/<resource>.<action>) or one of chatRoutes.
func chatRoute(r *http.Request) bool {
	if name, ok := strings.CutPrefix(r.URL.Path, "/v1/"); ok && r.Method == http.MethodPost &&
		strings.Contains(name, ".") && !strings.Contains(name, "/") {
		return true
	}
	_, pattern := chatRoutes.Handler(r)
	return pattern != ""
}

// asOwner is the identity a computer's own TOKEN (id, not a session's) acts as for r: its owner's
// login of ir_web. ok false: refused, answered.
func (s *Server) asOwner(w http.ResponseWriter, r *http.Request, id gate.Identity) (gate.Identity, bool) {
	info, _ := s.gate().Endpoint(id.App)
	if info.Owner == "" || !chatRoute(r) {
		refuse(w, http.StatusForbidden, "no_permission", "a computer's TOKEN is its executor's ("+execPath+"), and its owner's chat")
		return gate.Identity{}, false
	}
	owner, there := s.gate().Seen(info.Owner)
	if login := r.Header.Get(HeaderLogin); !there || login != "" && login != owner.ID {
		refuse(w, http.StatusForbidden, "no_such_login", "a computer's TOKEN speaks for its owner")
		return gate.Identity{}, false
	}
	return gate.Identity{App: gate.WebApp, Login: owner.ID, Name: owner.Name, Via: info.ID}, true
}
