package server

import (
	"cmp"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/gate"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/store"
)

// Server connections (服务端连接, docs/link.md): this Iridium dials out to another one over Satori
// and offers agents of its own there (package link). Here: their routes (a person in person,
// as the public address's), and the server as what a link needs of it (serverlink.Local).

// linkRoutes are the links' routes: a person not a guest, in person (admin): never an agent's ir,
// never an app. The TOKEN goes in and never out.
func (s *Server) linkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/internal/serverlinks", s.admin(func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, s.linkViews())
	}))
	mux.HandleFunc("POST /v1/internal/serverlinks", s.admin(func(w http.ResponseWriter, r *http.Request) {
		var req serverlink.NewLink
		if !readJSON(w, r, &req) {
			return
		}
		l, err := serverlink.Check(req)
		if err == nil {
			err = s.checkOffers(l.Offered)
		}
		if err != nil {
			refuse(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		// A name given is what that Iridium is called here (its app's): refused as the gate
		// refuses an app's name, before anything is made.
		if l.Named {
			if l.Name, err = s.peerName(l.Name, l.URL); err != nil {
				s.gateDone(w, err)
				return
			}
		}
		if l.Token == "" {
			// It pairs at B, by this Iridium's name there: the one given, else its own.
			// Its own: who makes the link (kumo, 2026-12-05: an Iridium is named as a person is,
			// never by its address); nobody named (the host's ir), its address's host.
			l.As = appName(cmp.Or(l.As, s.ownName()))
		}
		v, err := s.links.Add(l)
		if err != nil {
			s.error(w, err)
			return
		}
		// Linked again to the same address: that Iridium's app here, kept, takes the name given.
		if info, ok := s.gate().Endpoint(v.App); l.Named && v.App != "" && ok && info.Name != l.Name {
			if _, err := s.gate().UpdateProfile(v.App, gate.Profile{Name: &l.Name}); err != nil {
				s.logf("server: link %s: its app's name: %v", v.ID, err)
			} else {
				s.terminalsChanged()
			}
		}
		s.logf("server: %s linked this Iridium to %s (%s)", callerOf(r).Name, l.URL, l.ID)
		reply(w, http.StatusOK, v)
	}))
	// A pairing that ended (denied, expired, refused) asked of B again.
	mux.HandleFunc("POST /v1/internal/serverlinks/{id}/pair", s.admin(func(w http.ResponseWriter, r *http.Request) {
		switch err := s.links.Pair(r.PathValue("id")); {
		case errors.Is(err, serverlink.ErrNoLink):
			refuse(w, http.StatusUnprocessableEntity, "no_such_link", err.Error())
		case errors.Is(err, serverlink.ErrBad):
			refuse(w, http.StatusBadRequest, "bad_request", err.Error())
		case err != nil:
			s.error(w, err)
		default:
			reply(w, http.StatusOK, map[string]any{"ok": true})
		}
	}))
	mux.HandleFunc("DELETE /v1/internal/serverlinks/{id}", s.admin(func(w http.ResponseWriter, r *http.Request) {
		if err := s.links.Remove(r.PathValue("id")); err != nil {
			if errors.Is(err, serverlink.ErrNoLink) {
				refuse(w, http.StatusUnprocessableEntity, "no_such_link", err.Error())
				return
			}
			s.error(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"ok": true})
	}))
}

// linkViews are the links as listed: each by the name of its Iridium's app here, once it is one
// (renamed here, docs/link.md "名字").
func (s *Server) linkViews() []serverlink.View {
	vs := s.links.List()
	g := s.gate()
	for i, v := range vs {
		if info, ok := g.Endpoint(v.App); v.App != "" && ok {
			vs[i].Name = info.Name
		}
	}
	return vs
}

// peerName is name, given as a link to url is made, as what that Iridium is called here: one no
// app has, or the one its own app here has (of a link to url already, or of none: Peer takes it
// back). Else the gate's error.
func (s *Server) peerName(name, url string) (string, error) {
	g := s.gate()
	n, err := g.CheckName(name)
	if !errors.Is(err, gate.ErrNameTaken) {
		return n, err
	}
	if info, ok := g.Find(name); ok && info.Kind == gate.KindChannel && info.Type == linkAppType {
		vs := s.links.List()
		if i := slices.IndexFunc(vs, func(v serverlink.View) bool { return v.App == info.ID }); i < 0 || vs[i].URL == url {
			return info.Name, nil
		}
	}
	return "", err
}

// serverNameKey keeps this Iridium's own name, if it was given one.
const serverNameKey = "server:name"

// ownName is what this Iridium is called at another: its own name, else this machine's. Never
// its address, nor the name of the person who linked it: two Iridiums of one person were both
// that person (kumo, 2026-12-05).
func (s *Server) ownName() string {
	h, _ := os.Hostname()
	return cmp.Or(strings.TrimSpace(s.st.Kept(serverNameKey)), h, "Iridium")
}

// checkOffers: each offer is a kept role here, or a kind of agent this Iridium runs.
func (s *Server) checkOffers(os []serverlink.Offer) error {
	for _, o := range os {
		if o.Role != "" {
			r, ok := s.roleBy(o.Role)
			if !ok {
				return errors.New("offered " + o.Login + ": no role " + o.Role + " (GET internal/roles)")
			}
			if o.Agent != "" && string(o.Agent) != r.Agent {
				return errors.New("offered " + o.Login + ": role " + r.Name + " is " + r.Agent + ", not " + string(o.Agent))
			}
			continue
		}
		if !slices.ContainsFunc(agents.Describe(), func(a api.AgentInfo) bool { return a.Agent == o.Agent }) {
			return errors.New("offered " + o.Login + ": no agent " + string(o.Agent) + " (GET internal/agents)")
		}
	}
	return nil
}

// openLinks makes the links kept in the state directory (not run yet: startLinks).
func (s *Server) openLinks() {
	path := ""
	if dir := s.cfg.StatePath(); dir != "" {
		path = filepath.Join(dir, serverlink.FileName)
	}
	m, err := serverlink.New(path, linkLocal{s}, s.logf)
	if err != nil {
		s.logf("server: links: %v", err)
	}
	m.OnTokens = s.reloadSecrets
	m.OnChange = s.terminalsChanged
	s.links = m
}

// linkLocal is the server as a link's Local.
type linkLocal struct{ s *Server }

// linkAppType is the type B is shown as here: an Iridium.
const linkAppType = "iridium"

func (x linkLocal) Peer(app, name string) (string, error) {
	g := x.s.gate()
	if app != "" {
		if info, ok := g.Endpoint(app); ok && info.Kind == gate.KindChannel {
			return app, nil
		}
	}
	base := appName(name)
	// Linked before, its link taken away since (the app stays): the same Iridium, not a second
	// app of its name ("ir.otae.cc2", 2026-12-05).
	if info, ok := g.Find(base); ok && info.Kind == gate.KindChannel && info.Type == linkAppType &&
		!slices.ContainsFunc(x.s.links.List(), func(l serverlink.View) bool { return l.App == info.ID }) {
		return info.ID, nil
	}
	var err error
	for i := 1; i < 10; i++ {
		n := base
		if i > 1 {
			n = base + strconv.Itoa(i)
		}
		var info gate.EndpointInfo
		// Its TOKEN is nobody's: B speaks here only through the link.
		info, _, err = g.CreateApp(n, linkAppType)
		if err == nil {
			x.s.logf("server: %s is an app here as %s (%s)", name, info.Name, info.ID)
			return info.ID, nil
		}
		if !errors.Is(err, gate.ErrNameTaken) && !errors.Is(err, gate.ErrNameReserved) {
			break
		}
		if errors.Is(err, gate.ErrNameReserved) {
			base = "linked"
		}
	}
	return "", err
}

// appName is name as an app's may be (gate.NormalizeName): what may not be in one left out, at
// most gate.MaxNameLen-1 characters (a digit may follow); nothing left, "linked".
func appName(name string) string {
	var out []rune
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_' || r == '.' || r == ' ' {
			out = append(out, r)
		}
	}
	if len(out) >= gate.MaxNameLen {
		out = out[:gate.MaxNameLen-1]
	}
	n, err := gate.NormalizeName(string(out))
	if err != nil {
		return "linked"
	}
	return n
}

func (x linkLocal) Origin() string { return x.s.origin() }

// Back: B as an app here with a TOKEN of its own (a new one: the one it had, if any, is void),
// its offered logins approved here as the person who made the link allowed B with them.
func (x linkLocal) Back(app, name string, logins []api.PairLogin) (string, string, error) {
	s := x.s
	app, err := x.Peer(app, name)
	if err != nil {
		return "", "", err
	}
	_, tok, err := s.gate().RenewToken(app)
	if err != nil {
		return "", "", err
	}
	if err := s.pairLogins(app, api.Need{Pair: &api.PairRequest{Logins: cleanPair(api.PairRequest{Logins: logins}).Logins}}); err != nil {
		return "", "", err
	}
	s.terminalsChanged()
	return app, tok, nil
}

func (x linkLocal) Face() []byte {
	img, _, ok, err := x.s.st.Avatar(serverFaceKey)
	if err != nil || !ok {
		return nil
	}
	return img
}

// OfferFace: an offered role's own face (not its model's mark: B draws a login with none by its
// app's face); a kind of agent has none.
func (x linkLocal) OfferFace(o serverlink.Offer) []byte {
	if o.Role == "" {
		return nil
	}
	r, ok := x.s.roleBy(o.Role)
	if !ok {
		return nil
	}
	img, _, ok := x.s.face(store.RoleProfileKey(r.ID), "")
	if !ok {
		return nil
	}
	return img
}

func (x linkLocal) PeerFace(app string, img []byte) error {
	if _, err := x.s.gate().UpdateProfile(app, gate.Profile{Avatar: img}); err != nil {
		return err
	}
	x.s.terminalsChanged()
	return nil
}
