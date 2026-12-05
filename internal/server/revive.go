package server

// revive (internal/revive): the agents this Iridium ran at another computer, carried on by that
// computer's own Iridium over its link. Delete with that package.

import (
	"encoding/json"

	"github.com/kumoSleeping/iridium/internal/api"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/session"
)

// reviveAt (B): app's Iridium, connected to drive its agents here, is at computer machine
// (machineid.Hash): the sessions that ran at that computer's executor, of a kind it shares (a
// login named as the kind), become ones it runs; their next start asks it to carry each on.
func (s *Server) reviveAt(app, machine string) {
	rows, err := s.st.Machines()
	if err != nil {
		s.logf("server: revive: %v", err)
		return
	}
	there := map[string]bool{}
	for _, r := range rows {
		var k keptComputer
		if json.Unmarshal(r.Info, &k) == nil && k.MachineID == machine {
			there[r.Terminal] = true
		}
	}
	if len(there) == 0 {
		return
	}
	shared := map[string]bool{}
	for _, l := range s.sharesOf(app) {
		shared[l] = true
	}
	var done []string
	for _, r := range s.m.RanElsewhere() {
		if !there[r.Machine] || !shared[string(r.Agent)] {
			continue
		}
		b, _ := json.Marshal(linked{App: app, Login: string(r.Agent), Resume: r.ID})
		if err := s.st.Keep(linkedKey(r.ID), string(b)); err != nil {
			s.logf("server: revive %s: %v", r.ID, err)
			continue
		}
		if err := s.m.Relink(r.ID); err != nil {
			_ = s.st.Keep(linkedKey(r.ID), "")
			s.logf("server: revive %s: %v", r.ID, err)
			continue
		}
		s.logf("server: revive: %s is run by app %s's Iridium now", r.ID, app)
		done = append(done, r.ID)
	}
	if len(done) > 0 {
		s.m.Refresh(done)
	}
}

// reviveDrive (A): B's session id asks to be this computer's session open.Resume, which ran
// here for B (link.Serve has checked that, revive.RanFor), of the kind offer o is: that session,
// driven for B from now on, unless something else drives it.
func (s *Server) reviveDrive(app, id string, o serverlink.Offer, open serverlink.Open) (string, bool) {
	here := open.Resume
	if here == "" {
		return "", false
	}
	st, err := s.ss.State(here)
	if err != nil || (o.Agent != "" && st.Agent != api.Agent(o.Agent)) {
		return "", false
	}
	if by := s.st.Kept(session.DrivenKey + here); by != "" && by != app+"/"+id {
		return "", false
	}
	if err := s.st.Keep(drivesKey(app, id), here); err != nil {
		return "", false
	}
	if err := s.st.Keep(session.DrivenKey+here, app+"/"+id); err != nil {
		return "", false
	}
	s.m.Refresh([]string{here})
	s.logf("server: revive: session %s here carried on for %s of app %s", here, id, app)
	return here, true
}
