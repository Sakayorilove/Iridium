package server

import (
	"cmp"
	"encoding/json"
	"strings"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
)

// What this Iridium does once, the first time it starts past the release a step is of: data an
// older one left made as this one keeps it, so that no code goes on reading it as it was (kumo,
// 2026-12-05). Each step done is kept (upgradePrefix + its name) and never run again; one that
// failed is tried again at the next start. A step is deleted once every instance is past it.

const upgradePrefix = "upgrade:"

type upgradeStep struct {
	name string
	run  func(s *Server) error
}

var upgrades = []upgradeStep{
	{"0.2.108-link-sessions", (*Server).upgradeLinkSessions},
	{"0.2.109-file-refs", (*Server).upgradeFileRefs},
	{"0.2.109-usage-machine", (*Server).upgradeUsageMachine},
	{"0.2.109-models", (*Server).upgradeModels},
}

// upgrade runs each step not yet done, in order.
func (s *Server) upgrade() {
	for _, u := range upgrades {
		if s.st.Kept(upgradePrefix+u.name) != "" {
			continue
		}
		at := time.Now()
		if err := u.run(s); err != nil {
			s.logf("server: upgrade %s: %v (tried again at the next start)", u.name, err)
			continue
		}
		if err := s.st.Keep(upgradePrefix+u.name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			s.logf("server: upgrade %s: %v", u.name, err)
		}
		s.logf("server: upgrade %s done in %s", u.name, time.Since(at).Round(time.Millisecond))
	}
}

// upgradeLinkSessions keeps each session of the kind this Iridium had for another Iridium's agent
// before 0.2.108 as that Iridium's, to be carried on there the next time it connects
// (openPending); its directory here put aside.
func (s *Server) upgradeLinkSessions() error {
	for _, lg := range s.m.Legacies() {
		var old struct {
			App   string `json:"app"`
			Login string `json:"login"`
		}
		if v := s.st.Kept("link:" + lg.ID); v == "" || json.Unmarshal([]byte(v), &old) != nil || old.App == "" {
			s.logf("server: session %s of another Iridium: whose it is not known; left as it is", lg.ID)
			continue
		}
		kind := cmp.Or(lg.Kind, api.Agent(old.Login))
		if err := s.keepFar(lg.ID, farRow{App: old.App, Login: old.Login, Kind: kind, Pending: true}); err != nil {
			return err
		}
		s.far.Remote(old.App).Seed(api.SessionState{Session: api.Session{ID: lg.ID, Agent: kind}})
		_ = s.st.Keep("link:"+lg.ID, "")
		go func() {
			if err := s.m.Release(lg.ID); err != nil {
				s.logf("server: session %s of another Iridium: %v", lg.ID, err)
			}
		}()
		s.logf("server: session %s is another Iridium's (app %s) now", lg.ID, old.App)
	}
	return nil
}

// upgradeFileRefs: a message names its files by references of the session it is shown under
// (satori fileOwner: the channel, or the agent whose words it is). Ones from before 0.2.109 may
// name them by another's, the session they were given to then (a session made a channel since;
// a picture uploaded into one agent of a channel): each such file is given a link of its own
// (files.Link, good in any session), and the message names it by that.
func (s *Server) upgradeFileRefs() error {
	ms, err := s.st.MessagesWithFiles()
	if err != nil {
		return err
	}
	fixed, lost := 0, 0
	for _, row := range ms {
		var d channel.Data
		if json.Unmarshal([]byte(row.Data), &d) != nil || len(d.Files) == 0 {
			continue
		}
		owner := row.Channel
		if !d.Sent {
			owner = cmp.Or(d.Session, row.Channel)
		}
		changed := false
		for i, f := range d.Files {
			if f.Ref == "" || s.knownRef(owner, f.Ref) {
				continue
			}
			at, p := s.refElsewhere(row.Channel, owner, f)
			if p == "" {
				lost++
				continue
			}
			l, err := s.files.Link(at, p)
			if err != nil {
				lost++
				continue
			}
			d.Files[i].Ref = strings.TrimPrefix(l.Link, "ir:")
			changed = true
		}
		if !changed {
			continue
		}
		b, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if err := s.st.SetChannelMessageData(row.Channel, row.Seq, string(b)); err != nil {
			return err
		}
		fixed++
	}
	s.logf("server: upgrade: %d messages' files named anew, %d files found nowhere (left as they are)", fixed, lost)
	return nil
}

// knownRef: ref is a file of session id's here (or a link, any session's).
func (s *Server) knownRef(id, ref string) bool {
	_, err := s.files.Lookup(id, ref)
	return err == nil
}

// refElsewhere is the session and path f, named not by owner's reference, is of: one of
// channel's agents here, or the session an upload of f's path was given to.
func (s *Server) refElsewhere(ch, owner string, f api.FileRef) (string, string) {
	tried := map[string]bool{owner: true}
	try := func(id string) (string, string) {
		if id == "" || tried[id] || s.far.Far(id) != "" {
			return "", ""
		}
		tried[id] = true
		if p, err := s.files.Lookup(id, f.Ref); err == nil {
			return id, p
		}
		return "", ""
	}
	for _, a := range append([]string{ch}, s.ch.Agents(ch)...) {
		if at, p := try(a); p != "" {
			return at, p
		}
	}
	for _, id := range s.files.UploadSessions(f.Path) {
		if at, p := try(id); p != "" {
			return at, p
		}
	}
	return "", ""
}

// upgradeUsageMachine: a usage row from before the rows said where they ran (store migration 58)
// is given the computer its session is at (a hosted session's executor; any other, this one).
func (s *Server) upgradeUsageMachine() error {
	ids, err := s.st.UsageSessionsUnplaced()
	if err != nil {
		return err
	}
	for _, id := range ids {
		mid, _ := s.m.MachineOf(id)
		if err := s.st.PlaceUsage(id, mid); err != nil {
			return err
		}
	}
	s.logf("server: upgrade: the usage of %d sessions placed", len(ids))
	return nil
}

// upgradeModels: a model kept as an older Iridium named it, a session's or a role's, named as
// now (harness.ModelNamer: dsh's of before 2026-11-08, of no provider).
func (s *Server) upgradeModels() error {
	n, err := s.m.UpgradeModels()
	if err != nil {
		return err
	}
	s.logf("server: upgrade: %d models named as now", n)
	return nil
}
