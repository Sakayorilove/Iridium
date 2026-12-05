package server

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/upgrade"
)

// What this Iridium does once as the server is made (internal/upgrade: the steps of the other
// phases of a start are in upgrade_start.go). Append a step to upgrades; it runs after those
// before it.

const upgradePrefix = upgrade.Prefix

type upgradeStep struct {
	name string
	run  func(s *Server) error
}

var upgrades = []upgradeStep{
	{"0.2.109-file-refs", (*Server).upgradeFileRefs},
	{"0.2.109-shares", (*Server).upgradeShares},
	{"0.2.109-usage-machine", (*Server).upgradeUsageMachine},
	{"0.2.109-models", (*Server).upgradeModels},
	{"0.2.111-usage-link", (*Server).upgradeUsageLink},
	{"0.2.111-nicks", (*Server).upgradeNicks},
}

// upgrade runs each step not yet done, in order.
func (s *Server) upgrade() {
	steps := make([]upgrade.Step, len(upgrades))
	for i, u := range upgrades {
		steps[i] = upgrade.Step{Name: u.name, Run: func() error { return u.run(s) }}
	}
	upgrade.Run(s.st, steps, s.logf)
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

// upgradeUsageLink: the use of a session this Iridium ran for another (B) was counted to "link"
// before 0.2.111, no app or login here (the usage page said 已删除). Each such row is B's: the one
// its session is run for (drivenFor), or, that note gone (B done with it), the one Iridium
// linked here if there is one alone. Who called it at B was not kept: B's own (Via none).
func (s *Server) upgradeUsageLink() error {
	ids, err := s.st.UsageSessionsBy(oldLinkUsage)
	if err != nil || len(ids) == 0 {
		return err
	}
	only := ""
	if s.links != nil {
		if ls := s.links.List(); len(ls) == 1 {
			only = linkPeer{s: s, l: serverlink.Link{ID: ls[0].ID, App: ls[0].App}}.whose()
		}
	}
	var moved int64
	lost := 0
	for _, id := range ids {
		whose := cmp.Or(s.drivenFor(id), only)
		if whose == "" {
			lost++
			continue
		}
		n, err := s.st.RecountUsage(id, oldLinkUsage, whose)
		if err != nil {
			return err
		}
		moved += n
	}
	s.logf("server: upgrade: %d usage rows of %d sessions run for another Iridium counted to it; %d sessions not known whose", moved, len(ids)-lost, lost)
	return nil
}

// oldLinkUsage is what the use of a session run for another Iridium was counted to before 0.2.111.
const oldLinkUsage = "link"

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

// oldDefaultNick is a nick Iridium gave an agent before 0.2.111 as it joined a channel, not one
// chosen: its harness's name (agy's also by its Gemini model's code name) and hex digits of its
// session's id (Claude-b134).
var oldDefaultNick = regexp.MustCompile(`^(Agent|Claude|Codex|DeepSeek|Pi|Agy|Gemini|Argon|Hydrogen|Neon)-[0-9a-f]{4,}$`)

// upgradeNicks: before 0.2.111 Iridium gave each agent a nick (Claude-b134; a role's session its
// role's name, with hex digits of its own id after it where another had that: 克劳德大小姐-e444).
// Now an agent has none till it chooses one, and goes by its name (docs/channels.md "称呼"):
// those given are taken back; one chosen (Rin, Haku) stays. One of a session another Iridium runs
// is taken back too: its nick is that Iridium's (docs/link.md).
func (s *Server) upgradeNicks() error {
	nicks, err := s.st.Nicks()
	if err != nil {
		return err
	}
	far, err := s.st.KeptUnder(farPrefix)
	if err != nil {
		return err
	}
	n := 0
	for id, nick := range nicks {
		if _, isFar := far[farPrefix+id]; !isFar && !oldDefaultNick.MatchString(nick) && !withOwnDigits(nick, id) {
			continue
		}
		if err := s.st.SetNick(id, ""); err != nil {
			return err
		}
		n++
	}
	s.ch.Reread()
	s.logf("server: upgrade: %d nicks Iridium gave taken back", n)
	return nil
}

// withOwnDigits: nick is a name, "-" and hex digits that begin session's id (its hex digits, a
// dsh "session-" left out): one Iridium gave before 0.2.111 (克劳德大小姐-e444).
func withOwnDigits(nick, session string) bool {
	i := strings.LastIndex(nick, "-")
	if i <= 0 || len(nick)-i-1 < 4 {
		return false
	}
	digits := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			return r
		}
		return -1
	}, strings.ToLower(strings.TrimPrefix(session, "session-")))
	tail := nick[i+1:]
	return strings.Trim(tail, "0123456789abcdef") == "" && strings.HasPrefix(digits, tail)
}
