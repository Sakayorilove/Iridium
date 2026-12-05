package server

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/gate"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/satori"
)

// An agent of another Iridium in a channel here (kumo, 2026-12-05; docs/link.md "座位"): added
// as an agent is, any number of them, each by its own name: a seat (link/seat.go), a login of
// that Iridium's app made here for the channel and written among its people. That Iridium runs
// a session of its own for each.

// farApps are the Iridiums linked that take seats: each says so as it connects (POST
// internal/me/far), kept while this one runs. One that never said it is of a version before.
type farApps struct {
	mu   sync.Mutex
	able map[string]bool
}

func (f *farApps) set(app string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.able == nil {
		f.able = map[string]bool{}
	}
	f.able[app] = true
}

func (f *farApps) has(app string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.able[app]
}

// sharesKey keeps the logins app, another Iridium, shares here (what it offered as it was
// paired), a JSON list: its other logins are its people who spoke, and its seats.
func sharesKey(app string) string { return "shares:" + app }

// shared notes that app shares logins here.
func (s *Server) shared(app string, logins []string) {
	have := s.sharesOf(app)
	for _, l := range logins {
		if !slices.Contains(have, l) {
			have = append(have, l)
		}
	}
	b, _ := json.Marshal(have)
	if err := s.st.Keep(sharesKey(app), string(b)); err != nil {
		s.logf("server: what %s shares: %v", app, err)
	}
}

// sharesOf are the logins app shares here. None noted (paired before v0.2.101): its approved
// logins that are no person of its (their IDs there with ":", or "local") and no seat.
func (s *Server) sharesOf(app string) []string {
	var out []string
	if v := s.st.Kept(sharesKey(app)); v != "" && json.Unmarshal([]byte(v), &out) == nil {
		return out
	}
	all, err := s.st.Logins()
	if err != nil {
		return nil
	}
	for _, l := range all {
		if _, _, seat := serverlink.Seat(l.ID); l.App == app && !l.ApprovedAt.IsZero() && !seat && !strings.Contains(l.ID, ":") && l.ID != "local" {
			out = append(out, l.ID)
		}
	}
	return out
}

func (s *Server) farRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/internal/me/far", func(w http.ResponseWriter, r *http.Request) {
		c := callerOf(r)
		info, ok := s.gate().Endpoint(c.App)
		if c.agent || c.App == "" || c.Host() || !ok || info.Kind != gate.KindChannel || info.Type != linkAppType {
			forbid(w, errors.New("another Iridium's own TOKEN only"))
			return
		}
		if !s.far.has(c.App) {
			s.far.set(c.App)
			s.terminalsChanged()
		}
		reply(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /v1/internal/channels/{id}/far", s.nonGuestOnly(s.farAdd))
	mux.HandleFunc("DELETE /v1/internal/channels/{id}/far/{app}/{login}", s.nonGuestOnly(s.farRemove))
}

// farChannel is the channel of a seat's route as c may change its members: a person's own.
func (s *Server) farChannel(w http.ResponseWriter, r *http.Request) (caller, string, bool) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return c, "", false
	}
	if c.byAgent() {
		forbid(w, errors.New("an agent's ir may not add another Iridium's agent"))
		return c, "", false
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return c, "", false
	}
	return c, ch, true
}

// farAdd seats an agent of another Iridium in a channel (api.NewFar): the members with it.
func (s *Server) farAdd(w http.ResponseWriter, r *http.Request) {
	c, ch, ok := s.farChannel(w, r)
	if !ok {
		return
	}
	var req api.NewFar
	if !readJSON(w, r, &req) {
		return
	}
	info, found := s.gate().Endpoint(req.App)
	if !found || info.Kind != gate.KindChannel || info.Type != linkAppType {
		refuse(w, http.StatusBadRequest, "bad_request", "app: another Iridium linked here")
		return
	}
	if !s.far.has(req.App) {
		refuse(w, http.StatusConflict, "far_old", "that Iridium is not connected, or of a version before v0.2.101")
		return
	}
	base, there, err := s.st.Login(req.App, req.Login)
	if err != nil {
		s.error(w, err)
		return
	}
	if !there || base.ApprovedAt.IsZero() || !slices.Contains(s.sharesOf(req.App), req.Login) {
		refuse(w, http.StatusBadRequest, "bad_request", "login: one that Iridium shares here")
		return
	}
	wake := ""
	switch req.Wake {
	case "", "at":
	case "all":
		wake = "all"
	case "self":
		wake = serverlink.UserHash(s.satoriUser(c).ID)
	default:
		refuse(w, http.StatusBadRequest, "bad_request", "wake: at, self or all")
		return
	}
	nick := farNick(req.Nick, base.Name)
	// One name, one agent in the channel: a second of it is numbered.
	taken := map[string]bool{}
	all, err := s.st.Logins()
	if err != nil {
		s.error(w, err)
		return
	}
	people := s.ch.People(ch)
	for _, l := range all {
		if slices.Contains(people, channel.PersonMember(l.App, l.ID)) {
			taken[strings.ToLower(l.Name)] = true
		}
	}
	for _, a := range s.ch.Agents(ch) {
		taken[strings.ToLower(s.ch.Nick(a))] = true
	}
	name := nick
	for i := 2; taken[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s-%d", nick, i)
	}
	seat := serverlink.SeatID(req.Login, letters(6), wake)
	if !validLogin(seat) {
		refuse(w, http.StatusBadRequest, "bad_request", "login: its name is too long for a seat")
		return
	}
	if _, err := s.st.AddApprovedLogin(req.App, seat, name, time.Now()); err != nil {
		s.fault(w, err)
		return
	}
	// The face of what it is a seat of.
	if img, v, has, err := s.st.Avatar(loginAvatarKey(req.App, req.Login)); err == nil && has {
		_ = s.st.PutAvatar(loginAvatarKey(req.App, seat), img, v)
	}
	member := channel.PersonMember(req.App, seat)
	if err := s.ch.SetPeople(ch, append(slices.Clone(people), member), s.harnessOf); err != nil {
		_, _ = s.st.DeleteLogin(req.App, seat)
		s.memberFault(w, err)
		return
	}
	s.sat.LoginEvent(req.App, "login-added", satori.LoginInfo{ID: seat, Name: name})
	s.tellMembers(c, ch, fmt.Sprintf("@%s 加入了频道", name), channel.Event{Type: "join", Member: member, Nick: name, Name: info.Name})
	s.membersChanged()
	s.terminalsChanged()
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// farRemove takes a seat out of its channel, its login with it. One checked in the old way (an
// offered login itself among the people) is taken out of the people alone.
func (s *Server) farRemove(w http.ResponseWriter, r *http.Request) {
	c, ch, ok := s.farChannel(w, r)
	if !ok {
		return
	}
	app, login := r.PathValue("app"), r.PathValue("login")
	member := channel.PersonMember(app, login)
	people := s.ch.People(ch)
	info, found := s.gate().Endpoint(app)
	if !found || info.Type != linkAppType || !slices.Contains(people, member) {
		refuse(w, http.StatusNotFound, "not_found", "no such agent of another Iridium in the channel")
		return
	}
	name := login
	if l, there, _ := s.st.Login(app, login); there {
		name = l.Name
	}
	if err := s.ch.SetPeople(ch, slices.DeleteFunc(slices.Clone(people), func(p string) bool { return p == member }), s.harnessOf); err != nil {
		s.memberFault(w, err)
		return
	}
	if _, _, seat := serverlink.Seat(login); seat {
		if _, err := s.st.DeleteLogin(app, login); err != nil {
			s.logf("server: seat %s: %v", member, err)
		}
		_ = s.st.DeleteAvatar(loginAvatarKey(app, login))
	}
	s.tellMembers(c, ch, fmt.Sprintf("@%s 离开了频道", name), channel.Event{Type: "leave", Member: member, Nick: name})
	s.membersChanged()
	s.terminalsChanged()
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// farNick is the name asked for a seat as one may be called by it: no spaces, no "@", at most
// 32 letters; none asked, the name of what it is a seat of.
func farNick(asked, base string) string {
	n := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return '-'
		case r == '@' || r == '/' || unicode.IsControl(r):
			return -1
		}
		return r
	}, strings.TrimSpace(asked))
	if n == "" {
		n = base
	}
	if rs := []rune(n); len(rs) > 32 {
		n = string(rs[:32])
	}
	return n
}

// letters is n letters of a-z0-9, by chance.
func letters(n int) string {
	const set = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = set[int(b[i])%len(set)]
	}
	return string(b)
}
