package server

import (
	"encoding/json"
	"slices"
	"strings"
)

// What another Iridium shares here (docs/link.md): the logins it was paired with, kept by app.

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
		if l.App == app && !l.ApprovedAt.IsZero() && !strings.Contains(l.ID, ":") && !strings.Contains(l.ID, "~") && l.ID != "local" {
			out = append(out, l.ID)
		}
	}
	return out
}
