package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kumoSleeping/iridium/internal/access"
	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/deliver"
	"github.com/kumoSleeping/iridium/internal/gate"
	"github.com/kumoSleeping/iridium/internal/place"
	"github.com/kumoSleeping/iridium/internal/relay"
	"github.com/kumoSleeping/iridium/internal/satori"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
	"github.com/kumoSleeping/iridium/internal/transcript"
)

// Channels of several agents (docs/channels.md): who is in one, and where a message said there
// goes. A session's channel with its own agent alone is the session it always was (sendAs). With
// other sessions in it (subscriptions: they see what is said and speak with ir), a message is
// said in the channel and given only to the agents the rules wake (package deliver): each gets
// the words under their number and what the channel said since it last read it (package
// strategy plans it, assemble writes it, and what was given is kept: store.Injection).

// homeOf is the channel session id's agent was started for, when that is the one channel it is
// in: where what it writes in a turn it began itself is written when no call is open for it (a
// wake-up it set itself, a task's end told late; route.Router.Home). "" for any other.
func (s *Server) homeOf(id string) string {
	sp := s.spawnedOf(id)
	if sp == nil || sp.Channel == "" {
		return ""
	}
	if in := s.ch.Of(id); len(in) != 1 || in[0] != sp.Channel {
		return ""
	}
	return sp.Channel
}

func (s *Server) channelRoutes(mux *http.ServeMux) {
	s.scriptRoutes(mux)
	mux.HandleFunc("GET /v1/internal/channels/{id}/members", s.membersGet)
	mux.HandleFunc("POST /v1/internal/channels/{id}/members", s.nonGuestOr(s.launching, s.memberAdd))
	mux.HandleFunc("PATCH /v1/internal/channels/{id}/members/{member}", s.nonGuestOr(s.itself("member"), s.memberPatch))
	mux.HandleFunc("DELETE /v1/internal/channels/{id}/members/{member}", s.nonGuestOnly(s.memberRemove))
	mux.HandleFunc("POST /v1/internal/channels/{id}/archived/{member}", s.nonGuestOnly(s.memberRestore))
	mux.HandleFunc("PUT /v1/internal/channels/{id}/people", s.nonGuestOnly(s.peoplePut))
	mux.HandleFunc("GET /v1/internal/channels/{id}/avatar", s.avatarGet)
	mux.HandleFunc("PUT /v1/internal/channels/{id}/avatar", s.nonGuestOnly(s.avatarPut))
	mux.HandleFunc("DELETE /v1/internal/channels/{id}/avatar", s.nonGuestOnly(s.avatarPut))
	mux.HandleFunc("GET /v1/internal/channels/{id}/reads", s.readsGet)
	mux.HandleFunc("POST /v1/internal/channels/{id}/read", s.readPost)
	mux.HandleFunc("POST /v1/internal/reads", s.readsPost)
	mux.HandleFunc("GET /v1/internal/unread", s.unreadGet)
	mux.HandleFunc("POST /v1/internal/channels/{id}/continue", s.goOn)
	mux.HandleFunc("GET /v1/internal/ats", s.atsGet)
	mux.HandleFunc("GET /v1/internal/agents/{agent}/choices", s.nonGuestOnly(s.agentChoices))
	mux.HandleFunc("POST /v1/internal/dm", s.nonGuestOnly(s.dmPost))
	mux.HandleFunc("GET /v1/internal/sessions/{id}/injections", s.use(s.injections))
	s.profileRoutes(mux)
}

// channelOf is what the list of sessions marks id with: a channel's agents, and the channels a
// session is in. Each agent's kind (ChannelAgent.Agent) the list fills in, which knows it
// (markChannels).
func (s *Server) channelOf(id string) (agents []api.ChannelAgent, in []string) {
	if _, is := s.ch.Channel(id); is {
		ms, _ := s.ch.Members(id)
		for _, m := range ms {
			if m.Agent() {
				agents = append(agents, api.ChannelAgent{Session: m.Session, Nick: m.Nick})
			}
		}
	}
	in = s.ch.Of(id)
	// Started for a channel and not in it yet (addAgent, launch: its process starts, and the
	// list is told, before it joins): listed as in it already, or it is drawn as a session of
	// its own for that moment, a row that comes and goes (kumo, 2026-12-04).
	if ch, ok := s.joining.Load(id); ok && !slices.Contains(in, ch.(string)) {
		in = append(slices.Clone(in), ch.(string))
	}
	return agents, in
}

// membersChanged tells the pages a channel's members changed: the list of sessions again, and
// the state "channels" (a number that only goes up; a page reads the members again).
func (s *Server) membersChanged() {
	s.hub.Set("channels", s.channelsSeq.Add(1))
	s.m.PublishList()
}

// errNotMember: the caller sees the channel but is not one of its people.
var errNotMember = &access.Denied{Reason: "not one of this channel's people: it can be read, not spoken in"}

// notInChannel refuses an agent's ir that would speak or act in channel ch, which its session is
// no member of (kumo, 2026-12-06: Iridium decides which channels an agent is in, not the agent).
func (s *Server) notInChannel(c caller, ch string) error {
	return &access.Denied{Reason: fmt.Sprintf("your session is no member of channel %s: an agent speaks and acts only in a channel it is a member of (ir api internal/self lists them); a person of the channel adds it", ch)}
}

// inChannel checks that c may act in channel ch (docs/channels.md "人"): the host always; an
// agent's ir only where its session is a member (agent:<session>), whoever it acts for; else
// the caller's login, as the channel's people name it. Whoever is not may still read.
func (s *Server) inChannel(c caller, ch string) error {
	me := cmp.Or(c.session, c.Session)
	// A session is no channel: who may use it acts on it (using, its callers'), an agent on its
	// own and on one it shares a channel with.
	if _, is := s.ch.Channel(ch); !is {
		if me != "" && me != ch && !s.peers(me, ch) {
			return errNotMember
		}
		return nil
	}
	switch {
	case c.script != "":
		// A channel's script acts in its channel ("<channel>/<name>").
		if strings.HasPrefix(c.script, ch+"/") {
			return nil
		}
		return errNotMember
	case me != "":
		// An agent's ir: where its session is a member, whoever its turn acts for.
		if s.ch.In(ch, me) {
			return nil
		}
		return errNotMember
	case c.Host():
		return nil
	case s.ch.Has(ch, c.App, c.Login):
		return nil
	case c.Web() && !c.byAgent() && !s.nonGuest(c) && s.entersHere(c, ch):
		// A guest given the channel's folder group is one of its people, whoever they name
		// (kumo, 2026-12-02: worked out, not written in).
		return nil
	}
	return errNotMember
}

// mayAnswer: c may answer session id's asks (docs/channels.md "提问"): it may use the session,
// or it sees one of the channels the session's agent is a member of and may act there.
func (s *Server) mayAnswer(c caller, id string) error {
	_, err := s.using(c, id)
	if err != nil && s.answersIn(c, id) {
		return nil
	}
	return err
}

// answersIn: c, a person or an app, sees one of the channels session id's agent is a member of,
// and is one of those who act there.
func (s *Server) answersIn(c caller, id string) bool {
	if c.byAgent() {
		return false // people and apps answer; an agent, only where it may use the session
	}
	if !s.nonGuest(c) {
		// The asks of its own turns alone, in a channel it enters (mayAnswerAsGuest).
		st, err := s.ss.State(id)
		if err != nil || !slices.ContainsFunc(st.Asks, func(a api.Ask) bool {
			o, ok := s.askOriginOf(id, a.RequestID)
			return ok && o.ID() == c.ID() && o.App == c.App
		}) {
			return false
		}
		return slices.ContainsFunc(s.ch.Of(id), func(ch string) bool { return s.entersHere(c, ch) })
	}
	for _, ch := range s.ch.Of(id) {
		st, err := s.ss.State(ch)
		if err == nil && s.seenBy(c, st.Session) && s.inChannel(c, ch) == nil {
			return true
		}
	}
	return false
}

// memberOf is the member c is as a login.
func memberOf(c caller) string {
	if c.Login == "" {
		return channel.AppMember(c.App)
	}
	return channel.PersonMember(c.App, c.Login)
}

// harnessOf names session's harness, for a nick.
func (s *Server) harnessOf(id string) string {
	st, err := s.ss.State(id)
	if err != nil {
		return ""
	}
	return string(st.Agent)
}

// soloAgent returns the single agent session in channel ch, or "" if ch has 0 or 2+ agents.
func (s *Server) soloAgent(ch string) string {
	as := s.ch.Agents(ch)
	if len(as) == 1 {
		return as[0]
	}
	return ""
}

// seeingChannel is the channel ch names (its id, the start of it, or self: the caller's own) if
// c sees it.
func (s *Server) seeingChannel(c caller, ch string) (string, *api.SessionState, error) {
	ch, err := s.sessionArg(context.Background(), c, ch)
	if err != nil {
		return "", nil, err
	}
	st, err := s.ss.State(ch)
	if err != nil {
		return "", nil, err
	}
	if !s.seenBy(c, st.Session) {
		return "", nil, errNoSession
	}
	return ch, st, nil
}

// membersOf are channel ch's members as the API gives them.
func (s *Server) membersOf(c caller, ch string) (api.ChannelMembers, error) {
	ms, err := s.ch.Members(ch)
	if err != nil {
		return api.ChannelMembers{}, err
	}
	out := api.ChannelMembers{Channel: ch, Members: []api.ChannelMember{}, Joined: s.inChannel(c, ch) == nil, Me: memberOf(c)}
	for _, m := range ms {
		am := api.ChannelMember{Member: m.Member, Session: m.Session, Nick: m.Nick, Seen: m.Seen}
		if m.Agent() {
			am.On = m.On()
			if st, err := s.ss.State(m.Session); err == nil {
				am.Agent, am.Status, am.Cwd, am.Machine, am.Iridium = st.Agent, st.Status, st.Cwd, st.Machine, st.Iridium
				s.keepChoices(st)
				am.Name = s.sessionName(st)
				am.Model, am.Effort = satori.ModelID(*st), cmp.Or(st.Effort, st.EffortNow)
			}
			p := s.agentProfile(m.Session)
			am.Avatar, am.Role = p.Avatar, p.Role
		}
		out.Members = append(out.Members, am)
	}
	out.Archived = s.archivedOf(ch)
	return out, nil
}

func (s *Server) membersGet(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// memberFault answers with a membership's error.
func (s *Server) memberFault(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, channel.ErrOn):
		refuse(w, http.StatusUnprocessableEntity, "bad_on", err.Error())
	case errors.Is(err, channel.ErrNick), errors.Is(err, channel.ErrPeople):
		refuse(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, channel.ErrNoMember):
		refuse(w, http.StatusUnprocessableEntity, "no_such_member", err.Error())
	case errors.Is(err, channel.ErrMember):
		refuse(w, http.StatusConflict, "member", err.Error())
	default:
		s.error(w, err)
	}
}

// memberAdd puts an agent in the channel: a session there is (Session), or a new one started
// for it. Whoever may use that session, or start that agent there, may add it: a person, or an
// agent that is a member of the channel (ir).
func (s *Server) memberAdd(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, st, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	// An agent brings others only into a channel it is a member of.
	if me := cmp.Or(c.session, c.Session); me != "" && !s.ch.In(ch, me) {
		s.error(w, s.notInChannel(c, ch))
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	var req api.NewMember
	if !readJSON(w, r, &req) {
		return
	}
	// A guest: only its turn's agent, a new one into the channel it works for (guest.go).
	if !s.nonGuest(c) && (req.Session != "" || req.Cwd != "" || !s.launchIn(c, ch, req.Machine)) {
		s.error(w, errGuest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	id, err := s.addAgent(ctx, c, ch, st, req)
	if err != nil {
		s.memberFault(w, err)
		return
	}
	if m, ok := s.memberRow(ch, store.AgentMember(id)); ok {
		seq := s.tellMembers(c, ch, fmt.Sprintf("@%s 加入了频道", m.Nick), channel.Event{Type: "join", Member: m.Member, Nick: m.Nick, Name: s.agentName(id)})
		switch {
		case strings.TrimSpace(req.Text) != "":
			// Invited with words (an agent bringing one in to work with: kumo, 2026-11-16): said
			// by the one inviting, calling it, as any message there is.
			if _, err := s.sendAs(ctx, c, s.fromOf(c, ""), ch, api.Send{Text: "@" + m.Nick + " " + req.Text}); err != nil {
				// It is in all the same; the words were not said (409 behind: read, then say them).
				s.logf("server: channel %s: the words for @%s: %v", ch, m.Nick, err)
				s.membersChanged()
				s.memberFault(w, err)
				return
			}
		case seq > 0 && req.Greet:
			s.greet(c, ch, id, seq)
		}
	}
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	s.membersChanged()
	reply(w, http.StatusOK, out)
}

// addAgent puts an agent in channel ch (st: the channel's state) as c: session req.Session,
// which c may use, else a new session of req.Agent, started in req.Cwd at req.Machine (none:
// the channel's folder) as any session is: listed in its folder.
// Where it was started and by whom is kept (Spawned). The session it is.
func (s *Server) addAgent(ctx context.Context, c caller, ch string, st *api.SessionState, req api.NewMember) (string, error) {
	if req.Nick != "" && !deliver.ValidNick(req.Nick) {
		return "", channel.ErrNick
	}
	// A session is no channel: no agent joins one.
	if _, is := s.ch.Channel(ch); !is {
		return "", fmt.Errorf("%w: %s is a session, not a channel: an agent joins a channel", session.ErrBadRequest, ch)
	}
	id, started := req.Session, false
	if id != "" {
		full, err := s.sessionArg(ctx, c, id)
		if err != nil {
			return "", err
		}
		id = full
		if _, err := s.using(c, id); err != nil {
			return "", err
		}
		if s.ch.In(ch, id) {
			return "", channel.ErrMember
		}
		if _, is := s.ch.Channel(id); is {
			return "", fmt.Errorf("%w: %s is a channel, not an agent's session", session.ErrBadRequest, id)
		}
	} else {
		ns := api.NewSession{Agent: req.Agent, Cwd: cmp.Or(req.Cwd, st.Cwd), Machine: st.Machine, Model: req.Model, Mode: req.Mode,
			Effort: req.Effort, Preset: req.Preset, Attach: req.Attach, Role: req.Role, Persona: req.Persona, Avatar: req.Avatar, ForChannel: true}
		if req.Cwd != "" {
			ns.Machine = req.Machine
		} else if req.Machine != "" && req.Machine != st.Machine && !(place.IsHost(req.Machine) && st.Machine == "") {
			// At another computer than the channel's (host: here), no folder said: its scratch
			// folder there (where; kumo, 2026-12-03; its home before). The channel's folder is a
			// path of the channel's computer, and the computer asked for was let go with it: the
			// agent started here, with this computer's agent and model.
			ns.Machine, ns.Cwd = req.Machine, ""
		}
		ns.JoinTo = ch
		var err error
		if req.Agent == agents.Link {
			// Another Iridium's agent: its session made there, none here (docs/link.md "会话接口").
			id, err = s.farMember(ctx, c, ch, req)
		} else {
			id, err = s.create(ctx, c, ns)
		}
		if err != nil {
			return "", err
		}
		started = true
		defer s.joining.Delete(id)
		s.keepSpawned(id, api.Spawned{By: c.session, Channel: ch})
	}
	// Its nick with the joining: one that does not join keeps the nick it had.
	m, err := channel.Member{}, s.ring(ch, store.AgentMember(id), req.On)
	if err == nil {
		m, err = s.ch.Join(ch, id, req.On, req.Nick, s.harnessOf)
	}
	if err != nil {
		if started {
			// Not in the channel after all: not started for it either.
			if err := s.st.Keep(spawnedKey(id), ""); err != nil {
				s.logf("server: forgetting where %s was started: %v", id, err)
			}
			if _, far := s.farOf(id); far {
				s.farLeft(ctx, id)
			} else {
				_ = s.m.ArchiveTree(ctx, id, true)
			}
		}
		return "", err
	}
	s.logf("server: channel %s: %s joined as @%s (%s)", ch, id, m.Nick, m.Triggers)
	s.m.Refresh([]string{ch, id})
	return id, nil
}

// cleared: session next goes on in session old's place (/clear). It is in the channels old was
// in, under old's nick and face; what old started for a channel, next started. Old, in the archive, is in none of them any more.
func (s *Server) cleared(old, next string) {
	if err := s.ch.Moved(old, next); err != nil {
		s.logf("server: %s going on as %s: its channels: %v", old, next, err)
		return
	}
	if kept, err := s.st.KeptUnder(spawnedKey("")); err == nil {
		for key, v := range kept {
			var sp api.Spawned
			if json.Unmarshal([]byte(v), &sp) != nil || (sp.By != old && sp.Channel != old) {
				continue
			}
			if sp.By == old {
				sp.By = next
			}
			if sp.Channel == old {
				sp.Channel = next
			}
			s.keepSpawned(strings.TrimPrefix(key, spawnedKey("")), sp)
		}
	}
	s.facesChanged()
	s.membersChanged()
}

// channelRows are the channels, each as the list of sessions has it: no agent, in its folder, last active when something was last said in it.
func (s *Server) channelRows() []api.Session {
	var out []api.Session
	for _, c := range s.ch.Channels() {
		out = append(out, s.rowOf(c))
	}
	return out
}

// channelRow is channel id as channelRows has it.
func (s *Server) channelRow(id string) (api.Session, bool) {
	c, ok := s.ch.Channel(id)
	if !ok {
		return api.Session{}, false
	}
	return s.rowOf(c), true
}

func (s *Server) rowOf(c store.Channel) api.Session {
	row := api.Session{ID: c.ID, Cwd: c.Cwd, Machine: c.Machine, Title: c.Name, Status: api.StatusIdle, Bare: true,
		UpdatedAt: max(c.Created, s.st.ChannelTouched(c.ID)), DM: s.isDM(c.ID)}
	row.Grantable = s.grantable(c.ID) // the guest route's own test (guest.go)
	// Its last words under its name in the list, as a session's are (kumo, 2026-11-16: an
	// agent's reply there was not shown): who said them, what.
	if m, ok := s.ch.Latest(c.ID); ok {
		row.Last = s.lastSaid(m)
	}
	return row
}

// lastSaid is message m as a row of the list shows it under its name: who said it, what.
func (s *Server) lastSaid(m channel.Message) *api.LastSaid {
	// Render forwards before clipping the preview, while their closing tags are still present.
	// Files are shown by kind ([图片], [文件]), never by path.
	text := transcript.FilesAsWords(satori.ForwardWords(m.Text))
	for _, f := range m.D.Files {
		word := "[文件]"
		if f.Kind == api.FileKindImage {
			word = "[图片]"
		}
		if !strings.Contains(text, word) {
			text = strings.TrimSpace(text + " " + word)
		}
	}
	last := &api.LastSaid{Role: "user", Text: head(text, 200), From: m.Name, At: m.At}
	if id, agent := store.SessionOfMember(m.Author); agent {
		last.Role, last.From, last.Nick = "assistant", "", cmp.Or(s.ch.Nick(id), m.Name)
	} else if app, login, ok := strings.Cut(m.Author, "/"); ok {
		last.FromTerminal = botUser(app, login) // another app's login: "<app>/<login>" (kumo #270)
	} else {
		last.FromTerminal = m.Author
	}
	return last
}

// channelLast are the last words session id is listed with, where they are not its record's
// (rec); a channel's row is made whole by channelRows. A session's row is its record's last
// words, unless they were taken back.
func (s *Server) channelLast(id string, rec *api.LastSaid) (*api.LastSaid, bool) {
	if _, is := s.ch.Channel(id); is {
		return nil, false
	}
	return s.recordLast(id, rec)
}

// channelListChanged: message m was added, promoted from KindWork, finalized, revised, or edited
// in its channel. Refresh the sidebar list when the message can affect the row's preview.
func (s *Server) channelListChanged(m channel.Message) {
	if m.Kind == channel.KindUser || m.Kind == channel.KindSaid {
		s.listSoon()
	}
	if m.Kind == channel.KindUser || m.Kind == channel.KindSaid {
		s.unreadSoon() // a channel's end moved (unread.go)
	}
}

// channelAdded: message m was just written to its channel. Someone's words in a channel listed
// with them make the list again, shortly: m's writer may hold a session's lock.
func (s *Server) channelAdded(m channel.Message) {
	s.channelListChanged(m)
	// A line of the channel's own, an agent's error or ask: the subscriptions waiting for it
	// (subscribe.go).
	switch {
	case m.Kind == channel.KindNote && m.D.Event != nil:
		go s.eventHeard(m.Channel, m.Seq, m.D.Event, m.Text)
	case m.Kind == channel.KindError, m.Kind == channel.KindAsk:
		go s.eventHeard(m.Channel, m.Seq, &channel.Event{Type: m.Kind, Member: m.Author}, m.Text)
	}
}

// listSoon makes the list of sessions again in a moment, once for all asked for meanwhile.
func (s *Server) listSoon() {
	if s.listDue.Swap(true) {
		return
	}
	time.AfterFunc(listDelay, func() {
		s.listDue.Store(false)
		s.m.PublishList()
	})
}

// listDelay: how long listSoon gathers.
const listDelay = 200 * time.Millisecond

// createChannel makes a channel that is no session's as c (channel.create with no agent): in
// req.Cwd, with the people and agents req.Members names; then req.Text, its first words, said
// in it. Whoever may see that folder may make one there.
func (s *Server) createChannel(ctx context.Context, c caller, req api.NewSession) (string, error) {
	id := session.NewChannelID()
	first := req.Text
	req.Text = ""
	made, err := s.createChannelAs(ctx, c, req, id)
	if !made {
		return "", err
	}
	// Made by an agent's ir: that agent is in it, as whoever makes a group is (kumo, 2026-12-04);
	// an agent speaks only where it is a member (kumo, 2026-12-06).
	if st, e := s.ss.State(c.session); c.session != "" && e == nil && !st.Archived && !st.Subagent && !st.Bare {
		if m, e := s.ch.Join(id, c.session, nil, "", s.harnessOf); e != nil {
			s.logf("server: channel %s: %s, which made it, is not in it: %v", id, c.session, e)
		} else {
			s.logf("server: channel %s: %s, which made it, is in it as @%s", id, c.session, m.Nick)
			s.membersChanged()
		}
	}
	if err == nil && strings.TrimSpace(first) != "" {
		_, err = s.sendAs(ctx, c, s.fromOf(c, ""), id, api.Send{Text: first})
	}
	return id, err
}

// createChannelAs is createChannel under the id given; made: the channel is there, whatever
// came of setting it up.
func (s *Server) createChannelAs(ctx context.Context, c caller, req api.NewSession, id string) (made bool, err error) {
	if err := s.needNonGuest(c); err != nil {
		return false, err
	}
	setup := api.ChannelSetup{}
	if req.Members != nil {
		setup = *req.Members
	}
	for _, a := range setup.Agents {
		if a.Nick != "" && !deliver.ValidNick(a.Nick) {
			return false, &createError{fmt.Errorf("%w: %w", session.ErrBadRequest, channel.ErrNick)}
		}
	}
	if err := s.ch.Create(store.Channel{ID: id, Name: req.Name, Cwd: req.Cwd, Machine: req.Machine, Creator: c.ID()}); err != nil {
		return false, &createError{err}
	}
	if req.Machine != "" && !c.byAgent() {
		if err := s.st.SetOpener(id, c.ID()); err != nil {
			s.logf("server: opener of %s: %v", id, err)
		}
	}
	if err := s.m.ListChannel(id, req.Machine, req.Cwd, req.Caller); err != nil {
		s.logf("server: channel %s: listing it: %v", id, err)
	}
	if req.Workspace != 0 {
		if err := s.st.Assign(id, req.Workspace, true); err != nil {
			s.logf("server: channel %s: its group: %v", id, err)
		}
	}
	setup.Nick, setup.On = "", nil
	err = s.setUp(ctx, c, id, setup, req.Text)
	s.m.RefreshSoon([]string{id})
	return true, err
}

// spawnedKey is where what is kept of a session started for a channel is.
func spawnedKey(id string) string { return "spawned:" + id }

// keepSpawned keeps where session id was started and by whom.
func (s *Server) keepSpawned(id string, sp api.Spawned) {
	b, err := json.Marshal(sp)
	if err == nil {
		err = s.st.Keep(spawnedKey(id), string(b))
	}
	if err != nil {
		s.logf("server: keeping where %s was started: %v", id, err)
	}
}

// spawnedOf is where session id was started and by whom, if it was started for a channel.
func (s *Server) spawnedOf(id string) *api.Spawned {
	kept := s.st.Kept(spawnedKey(id))
	if kept == "" {
		return nil
	}
	var sp api.Spawned
	if json.Unmarshal([]byte(kept), &sp) != nil {
		return nil
	}
	return &sp
}

// peoplePut sets who the channel's people are; the one who sets them stays one.
func (s *Server) peoplePut(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if c.byAgent() {
		forbid(w, errors.New("an agent's ir may not change a channel's people"))
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	var req api.People
	if !readJSON(w, r, &req) {
		return
	}
	before := s.ch.People(ch)
	if err := s.setPeople(c, ch, req.People); err != nil {
		s.memberFault(w, err)
		return
	}
	after := s.ch.People(ch)
	ev := channel.Event{Type: "people", Everyone: slices.Contains(after, channel.Everyone)}
	// Added, removed: those who came in or went out, not an entry spelled another way (one login
	// gathered into everyone or its app's all is still in).
	for _, p := range after {
		// The host is one always: its own entry (it chose the people) is not news.
		if !s.coveredBy(before, p) && p != channel.Everyone && !strings.HasPrefix(p, gate.HostID+"/") {
			ev.Added = append(ev.Added, p)
		}
	}
	for _, p := range before {
		if !s.coveredBy(after, p) && p != channel.Everyone && !strings.HasPrefix(p, gate.HostID+"/") {
			ev.Removed = append(ev.Removed, p)
		}
	}
	if ev.Everyone != slices.Contains(before, channel.Everyone) || len(ev.Added)+len(ev.Removed) > 0 {
		text := "成员改为全体"
		if !ev.Everyone {
			text = fmt.Sprintf("成员改为 %d 个", len(after))
		}
		s.tellMembers(c, ch, text, ev)
	}
	s.membersChanged()
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// setUp makes new channel id as setup says: its people, its agents; then first, its first words,
// said in it. An agent that cannot
// be started leaves the channel without it, and a line of Iridium's in the channel says so.
func (s *Server) setUp(ctx context.Context, c caller, id string, setup api.ChannelSetup, first string) error {
	st, err := s.ss.State(id)
	if err != nil {
		return err
	}
	if err := s.setNewPeople(c, id, setup.People); err != nil {
		return fmt.Errorf("%w: %w", session.ErrBadRequest, err)
	}
	s.addOthers(ctx, c, id, st, setup.Agents)
	s.membersChanged()
	if strings.TrimSpace(first) != "" {
		if _, err := s.sendAs(ctx, c, s.fromOf(c, ""), id, api.Send{Text: first}); err != nil {
			return err
		}
	}
	return nil
}

// addOthers puts agents in new channel id (st: its state). One that cannot be started leaves the
// channel without it: the channel is made and stays, and says who is not in it and why (kumo,
// 2026-11-18: answered with an error, the page stayed where it was and each press made another).
func (s *Server) addOthers(ctx context.Context, c caller, id string, st *api.SessionState, agents []api.NewMember) error {
	for _, a := range agents {
		if _, err := s.addAgent(ctx, c, id, st, a); err != nil {
			s.logf("server: channel %s: adding %s: %v", id, a.Agent, err)
			who := cmp.Or(a.Nick, string(a.Agent), a.Role, a.Session)
			if a.Machine != "" {
				info, _ := s.gate().Endpoint(a.Machine)
				who += "（" + cmp.Or(info.Name, a.Machine) + "）"
			}
			s.sat.Note(id, fmt.Sprintf("%s 未加入：%s", who, s.MaskText(err.Error())), c.ID(), nil)
		}
	}
	return nil
}

// choicesTried is how many sessions of a kind are asked for their models, the latest first.
const choicesTried = 30

// probeWait is how long agentChoices waits for a kind's models asked of the agent where none of
// its sessions said them.
const probeWait = 20 * time.Second

// agentChoices is what a new agent of kind {agent} may be started with, on this computer (an
// agent runs nowhere else). No harness lists its models before it runs, so they are those the
// latest hosted session of the kind has; none (kumo, 2026-12-01: a Claude added had no model to
// pick), with ?probe=1 (on intent only) the agent's own, its process started and asked
// (session.ProbeModels), kept as a session's would be. One that cannot be asked: none, and the
// page adds it as it is.
func (s *Server) agentChoices(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	kind := api.Agent(r.PathValue("agent"))
	if ch := r.URL.Query().Get("channel"); ch != "" {
		if _, _, err := s.seeingChannel(c, ch); err != nil {
			s.error(w, err)
			return
		}
	}
	var out api.AgentChoices
	var err error
	if kind == agents.Link { // another Iridium's agent: that Iridium says (docs/link.md "会话接口")
		q := r.URL.Query()
		if err = s.linkMember(api.NewMember{App: q.Get("app"), Login: q.Get("login")}); err == nil {
			out, err = s.far.Remote(q.Get("app")).Choices(r.Context(), q.Get("login"))
		}
	} else {
		out, err = s.choicesOf(r.Context(), c, kind, r.URL.Query().Get("probe") == "1")
	}
	if err != nil {
		s.fault(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

// choicesOf is what a new agent of kind may be started with here (agentChoices); probe: its
// agent started and asked when no session has said.
func (s *Server) choicesOf(ctx context.Context, c caller, kind api.Agent, probe bool) (api.AgentChoices, error) {
	machine := ""
	out := api.AgentChoices{Models: []api.Model{}, Efforts: []string{}}
	// What one said last, kept (keepChoices), at once (kumo, 2026-11-15: the invite menu's models
	// pop as the chat's own do); the sessions are asked after, for the next time.
	if kept := s.st.Kept(choicesKey(kind, machine)); kept != "" && json.Unmarshal([]byte(kept), &out) == nil && len(out.Models) > 0 {
		// One asking of a kind at a place at a time: each makes the whole list, and a menu's
		// kinds, every page's, ask at once (otae, 2026-11-25: 57 of them at a time).
		if _, running := s.choosing.LoadOrStore(choicesKey(kind, machine), true); !running {
			go func() {
				defer s.choosing.Delete(choicesKey(kind, machine))
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_, _ = s.askChoices(ctx, c, kind, machine)
			}()
		}
	} else {
		got, err := s.askChoices(ctx, c, kind, machine)
		if err != nil {
			return out, err
		}
		if got == nil {
			got = s.probeChoices(ctx, kind, probe)
		}
		if got != nil {
			out = *got
		}
	}
	out.Presets = s.presetsAt(ctx, kind, machine)
	out.Attached = s.m.StartKeys(kind)
	s.nameChoices(&out, kind, machine)
	return out, nil
}

// nameChoices makes out say which model a new session of kind at machine runs when given none:
// the one its models mark Default (kept ones from before may still list "default": NamedModels);
// an agent that names none: Ran, the model its kind last ran there, a row added for one not
// listed. Picked: the level last picked for each model (session.EffortKey), by the id it ran as,
// else by its value.
func (s *Server) nameChoices(out *api.AgentChoices, kind api.Agent, machine string) {
	out.Models = api.NamedModels(out.Models)
	defer s.pickedEfforts(out, kind, machine)
	if _, ok := api.DefaultModel(out.Models); ok {
		return
	}
	ran := s.st.Kept(session.RanKey(kind, machine))
	if ran == "" {
		return
	}
	for _, m := range out.Models {
		if m.Value == ran || m.Resolved == ran || m.Name == ran {
			out.Ran = m.Value
			return
		}
	}
	out.Models, out.Ran = append([]api.Model{{Value: ran, Name: ran}}, out.Models...), ran
}

// pickedEfforts puts in out.Picked the level last picked for each of its models at machine.
func (s *Server) pickedEfforts(out *api.AgentChoices, kind api.Agent, machine string) {
	prefix := session.EffortKey(kind, machine, "")
	kept, err := s.st.KeptUnder(prefix)
	if err != nil || len(kept) == 0 {
		return
	}
	for _, m := range out.Models {
		for _, id := range []string{m.Resolved, m.Value} {
			if v := kept[prefix+id]; id != "" && v != "" {
				if out.Picked == nil {
					out.Picked = map[string]string{}
				}
				out.Picked[m.Value] = v
				break
			}
		}
	}
}

// presetsWait is how long the presets of kind at machine are waited for before the kept ones
// stand in (an agent's host's registry, which its channel keeps half a minute).
const presetsWait = 2 * time.Second

// presetsAt are the presets kind has at machine now (otae, 2026-11-22: the list a session saw
// before the agent's host was there stood in for the host's), kept for the next time; those kept last
// while it does not answer; nil for a kind with none.
func (s *Server) presetsAt(ctx context.Context, kind api.Agent, machine string) *api.Presets {
	if info, _ := agents.Get(kind); !info.Presets {
		return nil
	}
	ask := func(ctx context.Context, wait time.Duration) (*api.Presets, error) {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		if machine != "" {
			return nil, nil // of a session that ran at another computer: what was kept
		}
		p, err := s.m.PagePresets(ctx, kind)
		if err != nil || len(p.Presets) == 0 {
			return nil, err
		}
		if b, err := json.Marshal(p); err == nil {
			_ = s.st.Keep("presets:"+string(kind)+":"+machine, string(b))
		}
		return &p, nil
	}
	if p, _ := ask(ctx, presetsWait); p != nil {
		return p
	}
	// Slow the first time (its host reads each preset): asked on past this request, kept for the
	// next.
	go func() {
		if _, err := ask(context.Background(), 30*time.Second); err != nil {
			s.logf("server: presets of %s at %q: %v", kind, machine, err)
		}
	}()
	return s.keptPresets(kind, machine)
}

// keptPresets are the presets a session of kind at machine listed last (askChoices); nil for
// none, or a kind with none.
func (s *Server) keptPresets(kind api.Agent, machine string) *api.Presets {
	var p api.Presets
	if kept := s.st.Kept("presets:" + string(kind) + ":" + machine); kept == "" || json.Unmarshal([]byte(kept), &p) != nil || len(p.Presets) == 0 {
		return nil
	}
	return &p
}

// askChoices asks the latest hosted sessions of kind at machine that c sees for their models,
// keeping what the first that says them says (keepChoices); nil when none says them.
func (s *Server) askChoices(ctx context.Context, c caller, kind api.Agent, machine string) (*api.AgentChoices, error) {
	list, err := s.m.List(ctx)
	if err != nil {
		return nil, err
	}
	tried := 0
	for _, ss := range list {
		if ss.Agent != kind || !ss.Hosted || ss.Machine != machine || !s.seenBy(c, ss) {
			continue
		}
		if tried++; tried > choicesTried {
			break
		}
		// One that says its models (pi says them only while it runs: an idle one has its
		// efforts alone, and is passed over).
		if st, err := s.ss.State(ss.ID); err == nil && len(st.Models) > 0 {
			s.keepChoices(st)
			// An agent with presets (dsh): its list kept beside, for the invite menu.
			if info, _ := agents.Get(kind); info.Presets {
				if p, err := s.ss.SessionPresets(ctx, ss.ID); err == nil && len(p.Presets) > 0 {
					if b, err := json.Marshal(p); err == nil {
						_ = s.st.Keep("presets:"+string(kind)+":"+machine, string(b))
					}
				}
			}
			return &api.AgentChoices{Models: append([]api.Model{}, st.Models...), Efforts: append([]string{}, st.Efforts...)}, nil
		}
	}
	return nil, nil
}

// probeChoices are the models and efforts of kind as the agent says them (session.ProbeModels),
// kept (choicesKey); nil when it cannot say them in time, or at all (not installed, agy), or
// within a failure's backoff. start: asked for on intent (?probe=1: the page's + pointed at or
// pressed), its process started if need be; else only what a probe said lately, nothing started
// (a page's reading ahead as it idles).
func (s *Server) probeChoices(ctx context.Context, kind api.Agent, start bool) *api.AgentChoices {
	const machine = ""
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(s.probeWait, probeWait))
	defer cancel()
	models, efforts, err := s.m.ProbeModels(ctx, kind, start)
	if err != nil || len(models) == 0 {
		return nil
	}
	out := api.AgentChoices{Models: models, Efforts: append([]string{}, efforts...)}
	if b, err := json.Marshal(out); err == nil {
		if err := s.st.Keep(choicesKey(kind, machine), string(b)); err != nil {
			s.logf("server: keeping the choices of %s: %v", kind, err)
		}
	}
	return &out
}

// knownModels are the models kept for agent a at machine (keepChoices); nil if none.
func (s *Server) knownModels(a api.Agent, machine string) []api.Model {
	var c api.AgentChoices
	if kept := s.st.Kept(choicesKey(a, machine)); kept != "" && json.Unmarshal([]byte(kept), &c) == nil {
		return c.Models
	}
	return nil
}

// sessionName is satori.SessionName of st, its model named from the models kept for its agent
// where st has none (a session not running since the daemon started).
func (s *Server) sessionName(st *api.SessionState) string {
	n := *st
	if len(n.Models) == 0 {
		n.Models = s.knownModels(n.Agent, n.Machine)
	}
	return satori.SessionName(n)
}

func choicesKey(kind api.Agent, machine string) string {
	return "choices:" + string(kind) + ":" + machine
}

// keepChoices keeps the models and efforts session st says its kind has where it runs, if it
// says any and they are not those kept.
func (s *Server) keepChoices(st *api.SessionState) {
	// Without its models (an idle pi says its efforts alone) it would put over what has them.
	if len(st.Models) == 0 {
		return
	}
	b, err := json.Marshal(api.AgentChoices{Models: append([]api.Model{}, st.Models...), Efforts: append([]string{}, st.Efforts...)})
	if key := choicesKey(st.Agent, st.Machine); err == nil && s.st.Kept(key) != string(b) {
		if err := s.st.Keep(key, string(b)); err != nil {
			s.logf("server: keeping the choices of %s: %v", st.Agent, err)
		}
	}
}

// memberRow is member of channel ch as written.
func (s *Server) memberRow(ch, member string) (channel.Member, bool) {
	ms, _ := s.ch.Members(ch)
	for _, m := range ms {
		if m.Member == member {
			return m, true
		}
	}
	return channel.Member{}, false
}

// agentName is what session id's agent runs as now.
func (s *Server) agentName(id string) string {
	st, err := s.ss.State(id)
	if err != nil {
		return ""
	}
	return s.sessionName(st)
}

// tellMembers says in channel ch that its members changed: a line of Iridium's own (text, for
// those that only read words) with ev, which c did.
func (s *Server) tellMembers(c caller, ch, text string, ev channel.Event) int64 {
	ev.By = s.satoriUser(c).Name
	// An agent's ir: the agent, by its nick (not the app its session was opened from).
	if c.session != "" {
		if nick := s.ch.Nick(c.session); nick != "" {
			ev.By = nick
		}
	}
	return s.sat.Note(ch, text, c.ID(), &ev)
}

// greet asks session id's agent, just invited into channel ch by c (its line there, seq), to
// say a line there: hello, and who it is (kumo, 2026-11-16: an agent invited says a word, not
// a face that flashes up and goes). A turn of its own, as a message given to it is; not waited
// for.
func (s *Server) greet(c caller, ch, id string, seq int64) {
	by := s.satoriUser(c).Name
	words := cmp.Or(by, "Iridium") + relay.GreetAsk
	lk := s.relay.Chain.Person(ch, c.ID())
	o := s.originFor(c, c.session)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if _, err := s.relay.Deliver(ctx, relay.Delivery{Channel: ch, To: id, Seq: seq, Said: words, From: session.From(gate.HostID, ""), Link: lk, Origin: &o}); err != nil {
			s.logf("server: channel %s: greeting from %s: %v", ch, id, err)
		}
	}()
}

// DefaultPeople are a new channel's people when its maker names none (the user, 2026-11-13):
// the panel's logins and the host's own (its terminal, its ir), no Bot's; the one that makes it
// is one too (setPeople).
var DefaultPeople = []string{channel.AppMember(api.WebApp), channel.AppMember(gate.HostID)}

// setPeople makes people channel ch's, c with them (the host is one always). Not an app's login
// (an agent's ir in a turn an app began): an app is among a channel's people only as one not a
// guest names it (kumo, 2026-12-04: every app limited).
func (s *Server) setPeople(c caller, ch string, people []string) error {
	if len(people) > 0 && !slices.Contains(people, channel.Everyone) && c.App == gate.WebApp {
		if me := memberOf(c); !slices.Contains(people, me) && !slices.Contains(people, channel.AppMember(c.App)) {
			people = append(people, me)
		}
	}
	before := s.ch.People(ch)
	if err := s.ch.SetPeople(ch, people); err != nil {
		return err
	}
	// Set by one not a guest in person: the guests named enter it (guest.go).
	if s.panel(c) {
		s.entriesFollow(ch, before, s.ch.People(ch))
	}
	return nil
}

// setNewPeople makes the people of channel ch, just made by c, people; none named, the
// DefaultPeople. An app makes no channel (kumo, 2026-12-04), nor is one of a channel an agent
// of its turn starts.
func (s *Server) setNewPeople(c caller, ch string, people []string) error {
	if len(people) == 0 {
		people = slices.Clone(DefaultPeople)
	}
	return s.setPeople(c, ch, people)
}

func (s *Server) memberPatch(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	var p api.MemberPatch
	if !readJSON(w, r, &p) {
		return
	}
	// A nick is part of the agent's card: any member of a channel it is in may change it
	// (profile.go), and is not told of its own change again.
	// A person or an app that renames it must have the right to use that session, not merely be
	// one of this channel's people.
	if p.Nick != nil && c.session != "" {
		defer s.toldNow(c.session, r.PathValue("member"), "nick")
	} else if p.Nick != nil {
		if id, ok := store.SessionOfMember(r.PathValue("member")); ok {
			if _, err := s.using(c, id); err != nil {
				s.error(w, err)
				return
			}
		}
	}
	was, _ := s.memberRow(ch, r.PathValue("member"))
	if p.On != nil && was.Agent() {
		if err := s.ring(ch, was.Member, *p.On); err != nil {
			s.memberFault(w, err)
			return
		}
	}
	now, err := s.ch.Change(ch, r.PathValue("member"), p.Nick, p.On)
	if err != nil {
		s.memberFault(w, err)
		return
	}
	if was.Nick != "" && now.Nick != was.Nick {
		s.tellMembers(c, ch, fmt.Sprintf("@%s 改名为 @%s", was.Nick, now.Nick), channel.Event{Type: "rename", Member: now.Member, Nick: now.Nick, From: was.Nick})
	}
	var warn []string
	if now.Agent() && was.Triggers != now.Triggers {
		on := now.On()
		s.tellMembers(c, ch, fmt.Sprintf("@%s 唤醒：%s", now.Nick, s.onWords(on)), channel.Event{Type: "wake", Member: now.Member, Nick: now.Nick, On: on})
		s.readsChanged(ch) // the channel's own agent: how far it has read depends on it
		warn = s.loops(ch, now.Member)
	}
	s.membersChanged()
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	out.Warn = warn
	reply(w, http.StatusOK, out)
}

// Faces (docs/channels.md "头像"): a channel's; a session's own channel's agent's under the
// same id, and the channel's own beside it (?of=channel, roomKey). A session with none of its own has the one last given to a session of its model.

func channelAvatarKey(id string) string { return "c:" + id }

// modelAvatarKey is where the face of the sessions of st's model is kept; "" while the model is
// not known.
func modelAvatarKey(st *api.SessionState) string {
	if st == nil || st.Bare || st.Agent == "" {
		return ""
	}
	model := cmp.Or(st.Model, st.Pick)
	if model == "" || model == "default" {
		return ""
	}
	return "m:" + string(st.Agent) + ":" + model
}

// avatarOf is the face of channel ch (st its state): its own (an image, or an emoji or a colour
// drawn as one), else its model's.
func (s *Server) avatarOf(ch string, st *api.SessionState) (image []byte, version string, ok bool) {
	return avatarIn(liveFaces{s.st}, ch, st)
}

// avatarIn is avatarOf, looked up in src.
func avatarIn(src faceSrc, ch string, st *api.SessionState) (image []byte, version string, ok bool) {
	return faceIn(src, store.ChannelProfileKey(ch), modelAvatarKey(st))
}

// roomKey is the key of channel ch's card as a channel: a session's own channel's apart from
// its agent's (store.RoomProfileKey; kumo, 2026-11-16: the channel's face is not the agent's),
// another channel's the one it always had.
func (s *Server) roomKey(ch string) string {
	if _, own := s.ch.Channel(ch); own {
		return store.ChannelProfileKey(ch)
	}
	return store.RoomProfileKey(ch)
}

// channelFace is ch's face as a channel (GET …?of=channel): a channel's own, and without one
// none: the page draws its agents' (the user, 2026-11-16). A session's: the one its own channel
// was given when it was one (before 2026-12-05), else its agent's.
func (s *Server) channelFace(ch string, st *api.SessionState) (image []byte, version string, ok bool) {
	return s.channelFaceIn(liveFaces{s.st}, ch, st)
}

// channelFaceIn is channelFace, looked up in src.
func (s *Server) channelFaceIn(src faceSrc, ch string, st *api.SessionState) (image []byte, version string, ok bool) {
	if key := s.roomKey(ch); key != store.ChannelProfileKey(ch) {
		if img, v, ok := faceIn(src, key, ""); ok {
			return img, v, true
		}
		if len(s.ch.Agents(ch)) > 1 {
			return nil, "", false
		}
	}
	return avatarIn(src, ch, st)
}

// AgentAvatar is where the face of session id's agent is fetched; "" if it has none.
func (s *Server) AgentAvatar(id string) string {
	st, err := s.ss.State(id)
	if err != nil {
		return ""
	}
	if _, v, ok := s.avatarOf(id, st); ok {
		return "/v1/internal/channels/" + id + "/avatar?v=" + v
	}
	return ""
}

func (s *Server) avatarGet(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, st, err := s.seeingChannel(c, r.PathValue("id"))
	if errors.Is(err, errNoSession) {
		// An agent of a channel a guest enters: its face alone, not its session (guest.go).
		if id := r.PathValue("id"); s.seesUser(c, store.AgentMember(id)) { // its whole id
			if x, e := s.ss.State(id); e == nil {
				ch, st, err = id, x, nil
			}
		}
	}
	if err != nil {
		s.error(w, err)
		return
	}
	img, v, ok := s.avatarOf(ch, st)
	if r.URL.Query().Get("of") == "channel" {
		img, v, ok = s.channelFace(ch, st)
	}
	if !ok {
		refuse(w, http.StatusNotFound, "not_found", "no avatar")
		return
	}
	serveFace(w, r, img, v)
}

// avatarPut gives channel {id} a face (the body: a PNG, JPEG or WebP image, or JSON with it in
// base64), or with DELETE
// takes it away. A session's is also kept for its model: the sessions of that model with none
// of their own have it, those started later too. Any of the channel's members may, its agents
// too (kumo, 2026-11-17: an agent asked to change a face was refused here, though its card's
// PATCH let it).
func (s *Server) avatarPut(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, st, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.st.DeleteAvatar(channelAvatarKey(ch)); err != nil {
			s.fault(w, err)
			return
		}
	} else {
		img, v, ok := avatarBody(w, r)
		if !ok {
			return
		}
		for _, key := range []string{channelAvatarKey(ch), modelAvatarKey(st)} {
			if key == "" {
				continue
			}
			if err := s.st.PutAvatar(key, img, v); err != nil {
				s.fault(w, err)
				return
			}
		}
	}
	// An image, or none: not the emoji or the colour it may have had.
	if p := s.st.Profile(store.ChannelProfileKey(ch)); p.Avatar != "" {
		p.Avatar = ""
		if err := s.st.SetProfile(store.ChannelProfileKey(ch), p); err != nil {
			s.fault(w, err)
			return
		}
	}
	// The pages draw the faces again.
	s.facesChanged()
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// viewers are the people looking at each channel now: by channel, by member, how many pages of
// theirs have it open.
type viewers struct {
	mu sync.Mutex
	of map[string]map[string]*api.Viewer
}

// viewing: c has channel ch open on a page, until the func it gives is called. The pages are
// told who is looking (the carried state "viewers:<ch>"). Not the host's login, as among the
// readers (readsOf): a page at the host (the local page, a tool through the socket) is Iridium
// itself, no one looking.
func (s *Server) viewing(c caller, ch string) func() {
	me, name := memberOf(c), s.satoriUser(c).Name
	if strings.HasPrefix(me, gate.HostID+"/") {
		return func() {}
	}
	change := func(by int) {
		s.viewers.mu.Lock()
		if s.viewers.of == nil {
			s.viewers.of = map[string]map[string]*api.Viewer{}
		}
		in := s.viewers.of[ch]
		if in == nil {
			in = map[string]*api.Viewer{}
			s.viewers.of[ch] = in
		}
		v := in[me]
		if v == nil {
			v = &api.Viewer{Member: me, Name: name, Since: time.Now().UnixMilli()}
			in[me] = v
		}
		if v.Pages += by; v.Pages <= 0 {
			delete(in, me)
		}
		if len(in) == 0 {
			delete(s.viewers.of, ch)
		}
		s.viewers.mu.Unlock()
		s.hub.Set("viewers:"+ch, s.viewersOf(ch))
	}
	change(1)
	return func() { change(-1) }
}

// viewersOf are the people looking at channel ch now, the first to open it first.
func (s *Server) viewersOf(ch string) []api.Viewer {
	s.viewers.mu.Lock()
	defer s.viewers.mu.Unlock()
	out := []api.Viewer{}
	for _, v := range s.viewers.of[ch] {
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b api.Viewer) int {
		return cmp.Or(cmp.Compare(a.Since, b.Since), cmp.Compare(a.Member, b.Member))
	})
	return out
}

// readsOf is how far each member has read channel ch: the people that opened it, as they said
// (readPost); its agents, as far as each was given. The agent of a session that is its alone
// has all of it, whatever it is set to receive (everything said there is sent to it). Among
// several, the channel's own agent has what it was given and what it said itself: what named
// another was not given to it, though it receives all that names nobody. Not the host's login:
// it is Iridium itself on the page, no reader among the people (the owner, 2026-11-15).
func (s *Server) readsOf(ch string) api.ChannelReads {
	out := api.ChannelReads{Channel: ch, End: s.ch.End(ch), Readers: []api.Reader{}}
	rows, err := s.st.ChannelReads(ch)
	if err != nil {
		s.logf("server: channel %s: who read it: %v", ch, err)
	}
	for _, r := range rows {
		if r.Reader == gate.HostID || strings.HasPrefix(r.Reader, gate.HostID+"/") {
			continue
		}
		out.Readers = append(out.Readers, api.Reader{Member: r.Reader, Name: r.Name, Seq: min(r.Seq, out.End), At: r.At})
	}
	ms, _ := s.ch.Members(ch)
	for _, m := range ms {
		if !m.Agent() {
			continue
		}
		rd := api.Reader{Member: m.Member, Nick: m.Nick, Seq: m.Seen}
		if st, err := s.ss.State(m.Session); err == nil {
			rd.Agent, rd.Name = st.Agent, s.sessionName(st)
		}
		out.Readers = append(out.Readers, rd)
	}
	return out
}

// seen: session's agent was given channel ch up to message seq; the pages are told.
func (s *Server) seen(ch, session string, seq int64) {
	s.ch.Seen(ch, session, seq)
	s.readsChanged(ch)
}

// readsChanged tells the pages how far channel ch is read now (the carried state "reads:<ch>").
func (s *Server) readsChanged(ch string) { s.hub.Set("reads:"+ch, s.readsOf(ch)) }

func (s *Server) readsGet(w http.ResponseWriter, r *http.Request) {
	ch, _, err := s.seeingChannel(callerOf(r), r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	reply(w, http.StatusOK, s.readsOf(ch))
}

// readPost: the person who calls has read the channel up to a message. A login's own; an
// agent's place is what it was given.
func (s *Server) readPost(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if c.byAgent() {
		forbid(w, errors.New("an agent has read what it was given: its place is not set by hand"))
		return
	}
	var req api.Read
	if !readJSON(w, r, &req) {
		return
	}
	seq := min(req.Seq, s.ch.End(ch))
	if seq < 1 {
		refuse(w, http.StatusBadRequest, "bad_request", "seq: the number of a message of the channel")
		return
	}
	moved, err := s.st.SetChannelRead(ch, memberOf(c), s.satoriUser(c).Name, seq)
	if err != nil {
		s.fault(w, err)
		return
	}
	if moved {
		s.readsChanged(ch)
		s.unreadSoon() // its other devices (unread.go)
	}
	s.readTo(ch, readerOf(c), seq, seq >= s.ch.End(ch)) // what named it up to there (ats.go)
	reply(w, http.StatusOK, s.readsOf(ch))
}

// memberRemove takes a member out; an agent's session stays, as any session.
func (s *Server) memberRemove(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	member := r.PathValue("member")
	// An agent of the channel takes an agent out as a person does, itself too (kumo, 2026-12-04:
	// its ir was refused, and one done with its work stayed till a person pressed 移出). It
	// archives only a session it started itself; the people it never changes.
	if c.byAgent() && !s.ch.In(ch, c.session) {
		forbid(w, errors.New("an agent's ir changes the members of a channel its agent is in"))
		return
	}
	if id, _ := store.SessionOfMember(member); c.byAgent() && r.URL.Query().Get("archive") == "1" {
		if sp := s.spawnedOf(id); c.session == "" || sp == nil || sp.By != c.session {
			forbid(w, errors.New("an agent's ir archives only a session it started itself; without archive the member is only taken out"))
			return
		}
	}
	// Agents alone: the people are set whole (PUT …/people), which keeps whoever sets them in.
	if _, ok := store.SessionOfMember(member); !ok {
		refuse(w, http.StatusBadRequest, "bad_request", "member: an agent (agent:<session>); the people are set with PUT …/people")
		return
	}
	was, _ := s.memberRow(ch, member)
	// ?archive=1: its session archived with it, in the one step (移出并归档, kumo, 2026-11-26):
	// archived first, so the list never has it out of the channel and not yet archived (shown in
	// its folder a moment, then gone).
	if r.URL.Query().Get("archive") == "1" {
		id, _ := store.SessionOfMember(member)
		if _, err := s.using(c, id); err != nil {
			s.error(w, err)
			return
		}
		if _, far := s.farOf(id); !far { // another Iridium's: done with once in no channel (farLeft)
			if err := s.m.ArchiveTree(r.Context(), id, true); err != nil {
				s.error(w, err)
				return
			}
		}
	}
	if err := s.ch.Leave(ch, member); err != nil {
		s.memberFault(w, err)
		return
	}
	if id, _ := store.SessionOfMember(member); id != "" {
		s.farLeft(r.Context(), id)
	}
	if r.URL.Query().Get("archive") == "1" && was.Agent() {
		s.keepArchived(ch, was)
	}
	if was.Agent() {
		s.tellMembers(c, ch, fmt.Sprintf("@%s 离开了频道", was.Nick), channel.Event{Type: "leave", Member: member, Nick: was.Nick})
	}
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	refresh := []string{ch}
	if id, ok := store.SessionOfMember(member); ok {
		refresh = append(refresh, id)
	}
	s.m.Refresh(refresh)
	s.membersChanged()
	reply(w, http.StatusOK, out)
}

// injections is all a session keeps of what it was given (store.InjectionsKept, newest first):
// the page shows each of its record's blocks as it was given (web/src/chat/given.ts).
func (s *Server) injections(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Injections(r.PathValue("id"), 0)
	if err != nil {
		s.fault(w, err)
		return
	}
	out := []api.Injection{}
	for _, in := range rows {
		out = append(out, api.Injection{ID: in.ID, Channel: in.Channel, Seq: in.Seq, Input: in.Input, At: in.At, Record: json.RawMessage(in.Record)})
	}
	reply(w, http.StatusOK, out)
}

// ---- where a message goes ----

// sendChannel says req in channel ch as c and gives it to the agents it wakes (relay.Post): c
// sees the channel and is one of its people; a person needs the right to use each agent the
// message names (wakeCheck).
func (s *Server) sendChannel(ctx context.Context, c caller, from, ch string, req api.Send) (api.SendReply, error) {
	st, err := s.ss.State(ch)
	if err != nil {
		return api.SendReply{}, err
	}
	if !s.seenBy(c, st.Session) {
		return api.SendReply{}, errNoSession
	}
	if err := s.inChannel(c, ch); err != nil {
		return api.SendReply{}, err
	}
	text, images, err := s.files.Message(ch, req.Text, req.Attachments)
	if err != nil {
		return api.SendReply{}, fileErr{err}
	}
	u := s.satoriUser(c)
	if tag := s.m.SourceTag(from); tag != "" {
		u.Name = tag
	}
	return s.relay.Post(ctx, relay.Post{Channel: ch, Text: req.Text, Given: text, Images: images, Files: s.files.Refs(ch, req.Attachments),
		ID: req.ID, Quote: req.Quote, From: from, User: u, Member: readerOf(c), Session: c.session, By: c.ID(),
		Origin: s.originFor(c, c.session), Device: s.deviceOfCaller(c), May: func(t string) error { return s.wakeCheck(c, ch, t) }})
}

// channelName is what channel ch goes by: its name, else its title. Asked for a block of a page
// at a time, so its name alone is read, not its whole state (otae, 2026-11-25).
func (s *Server) channelName(ch string) string {
	return s.MaskText(s.m.Called(ch))
}

// goOn: a person goes on where agents passing a message on were paused (继续; kumo, 2026-11-26):
// the run begins anew as their speaking begins it, and the message paused is passed on as it was
// to be. Once for each message.
func (s *Server) goOn(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, _, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if c.byAgent() {
		forbid(w, errors.New("a person goes on, not an agent"))
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	var req api.Read
	if !readJSON(w, r, &req) {
		return
	}
	switch err := s.relay.GoOn(ch, req.Seq, c.ID(), s.satoriUser(c).Name); {
	case errors.Is(err, relay.ErrNotAgents):
		refuse(w, http.StatusUnprocessableEntity, "no_such_message", err.Error())
		return
	case errors.Is(err, relay.ErrGoneOn):
		refuse(w, http.StatusConflict, "conflict", err.Error())
		return
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// dms are the channels that are two people's ("dm:<the two>" kept in the store names each).
type dms struct {
	making sync.Mutex // one is looked up and made at a time (dmPost)
	mu     sync.Mutex
	of     map[string]bool
	read   bool
}

// mark: channel id is (on) or is not two people's.
func (s *Server) markDM(id string, on bool) {
	s.dms.mu.Lock()
	defer s.dms.mu.Unlock()
	s.dms.load(s.st)
	if on {
		s.dms.of[id] = true
	} else {
		delete(s.dms.of, id)
	}
}

// load reads them from the store, once; with d.mu held.
func (d *dms) load(st *store.Store) {
	if d.read || st == nil {
		return
	}
	d.read, d.of = true, map[string]bool{}
	if kept, err := st.KeptUnder("dm:"); err == nil {
		for _, id := range kept {
			if id != "" {
				d.of[id] = true
			}
		}
	}
}

// any: there is one at all.
func (d *dms) any() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.of) > 0
}

// isDM: channel id is two people's.
func (s *Server) isDM(id string) bool {
	s.dms.mu.Lock()
	defer s.dms.mu.Unlock()
	s.dms.load(s.st)
	return s.dms.of[id]
}

// dmPost opens the channel of two people (POST /v1/internal/dm {user}): the caller and the login
// whose Satori user id user is (the host's: "local"). The same two always have the same one,
// made at first with no agent, its people the two, in the scratch folder here (docs/channels.md "私聊");
// only the two see it, whatever folders they may see.
func (s *Server) dmPost(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	var req struct {
		User string `json:"user"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.User == "" {
		refuse(w, http.StatusBadRequest, "bad_request", "user: whom to talk to, by their user id")
		return
	}
	them, name := "", ""
	if req.User == gate.HostID {
		them, name = channel.AppMember(gate.HostID), s.Tag(gate.HostID)
	} else if ls, err := s.st.Logins(); err == nil {
		for _, l := range ls {
			if (l.ID == req.User || botUser(l.App, l.ID) == req.User) && !l.ApprovedAt.IsZero() {
				them, name = channel.PersonMember(l.App, l.ID), l.Name
				break
			}
		}
	}
	me := memberOf(c)
	if c.Host() {
		me = channel.AppMember(gate.HostID)
	}
	if them == "" {
		refuse(w, http.StatusUnprocessableEntity, "no_such_user", "no login "+req.User)
		return
	}
	if them == me {
		refuse(w, http.StatusBadRequest, "bad_request", "talking to oneself")
		return
	}
	pair := []string{me, them}
	slices.Sort(pair)
	key := "dm:" + strings.Join(pair, "|")
	// Looked up and made under one lock: the same two asking at once get the same one.
	s.dms.making.Lock()
	defer s.dms.making.Unlock()
	if id := s.st.Kept(key); id != "" {
		if _, ok := s.ch.Channel(id); ok {
			reply(w, http.StatusOK, map[string]string{"channel": id})
			return
		}
	}
	// In the scratch folder here (kumo, 2026-12-03; the home before): no folder of its own.
	home, err := s.scratchAt(r.Context(), "")
	if err != nil {
		s.fault(w, err)
		return
	}
	// Made as the host: two people's channel is no folder's to allow (its people are the two).
	// Known as theirs before it is there, so that it is never listed to anyone else.
	id := session.NewChannelID()
	s.markDM(id, true)
	if made, err := s.createChannelAs(r.Context(), caller{Identity: localIdentity, socket: true}, api.NewSession{Cwd: home, Members: &api.ChannelSetup{People: pair}}, id); err != nil {
		if !made {
			s.markDM(id, false)
		}
		s.error(w, err)
		return
	}
	if err := s.ch.Rename(id, s.satoriUser(c).Name+" · "+name); err != nil {
		s.logf("server: dm %s: naming it: %v", id, err)
	}
	if err := s.st.Keep(key, id); err != nil {
		s.logf("server: dm %s: keeping it: %v", id, err)
	}
	s.membersChanged()
	reply(w, http.StatusOK, map[string]string{"channel": id})
}

// EditGiven changes message seq of channel ch where it waits in the queues of the agents it
// was given to (satori.Backend; relay.EditGiven), as c may.
func (b satoriBackend) EditGiven(c satori.Caller, ch string, seq int64, old string, text *string) (int, error) {
	return b.s.relay.EditGiven(ch, seq, old, text, func(t string) error { return b.s.wakeCheck(callerAs(c), ch, t) })
}

// avatarBody is the image a PUT of a face carries (the image itself, or JSON {"avatar": base64 or
// a data: URL}), made into a face (gate.MakeAvatar); when it is not one it has answered.
func avatarBody(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2*gate.MaxAvatarBytes))
	if err != nil {
		refuse(w, http.StatusRequestEntityTooLarge, "avatar_too_large", "at most 2 MB")
		return nil, "", false
	}
	// As JSON: {"avatar": the image in base64, or a data: URL}.
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		var body struct {
			Avatar string `json:"avatar"`
		}
		if json.Unmarshal(data, &body) != nil {
			refuse(w, http.StatusBadRequest, "bad_request", "avatar: the image in base64")
			return nil, "", false
		}
		b64 := body.Avatar
		if strings.HasPrefix(b64, "data:") {
			_, b64, _ = strings.Cut(b64, ",")
		}
		if data, err = base64.StdEncoding.DecodeString(b64); err != nil {
			refuse(w, http.StatusBadRequest, "bad_request", "avatar: the image in base64")
			return nil, "", false
		}
	}
	img, v, err := gate.MakeAvatar(data)
	switch {
	case errors.Is(err, gate.ErrAvatarTooLarge):
		refuse(w, http.StatusRequestEntityTooLarge, "avatar_too_large", "at most 2 MB")
		return nil, "", false
	case err != nil:
		refuse(w, http.StatusUnprocessableEntity, "avatar_format", "a PNG, JPEG or WebP image")
		return nil, "", false
	}
	return img, v, true
}

// ---- the agents a channel archived ----

// An agent taken out and archived (移出并归档) is remembered by the channel it left, with its
// nick and what woke it, so its 归档 lists it and one press brings it back to work there (kumo,
// 2026-11-27): its session out of the archive and in the channel again, in one step.

type archivedMember struct {
	At   int64         `json:"at"`
	Nick string        `json:"nick"`
	On   []api.Trigger `json:"on,omitempty"`
}

func archivedKey(ch, member string) string { return "archived:" + ch + "/" + member }

func (s *Server) keepArchived(ch string, m channel.Member) {
	b, _ := json.Marshal(archivedMember{At: time.Now().UnixMilli(), Nick: m.Nick, On: m.On()})
	if err := s.st.Keep(archivedKey(ch, m.Member), string(b)); err != nil {
		s.logf("server: channel %s: keeping %s as archived: %v", ch, m.Member, err)
	}
}

// archivedOf are ch's archived agents whose sessions are still in the archive, newest first.
func (s *Server) archivedOf(ch string) []api.ChannelMember {
	kept, err := s.st.KeptUnder(archivedKey(ch, ""))
	if err != nil || len(kept) == 0 {
		return nil
	}
	type one struct {
		at int64
		m  api.ChannelMember
	}
	var all []one
	for k, v := range kept {
		var a archivedMember
		if v == "" || json.Unmarshal([]byte(v), &a) != nil {
			continue
		}
		member := strings.TrimPrefix(k, archivedKey(ch, ""))
		id, ok := store.SessionOfMember(member)
		if !ok || s.ch.In(ch, id) {
			continue
		}
		st, err := s.ss.State(id)
		if err != nil || !st.Archived {
			continue
		}
		am := api.ChannelMember{Member: member, Session: id, Nick: a.Nick, On: a.On, Agent: st.Agent, Status: st.Status, Cwd: st.Cwd, Machine: st.Machine, Iridium: st.Iridium, Name: s.sessionName(st)}
		p := s.agentProfile(id)
		am.Avatar, am.Role = p.Avatar, p.Role
		all = append(all, one{a.At, am})
	}
	slices.SortFunc(all, func(a, b one) int { return cmp.Compare(b.at, a.at) })
	out := make([]api.ChannelMember, len(all))
	for i, o := range all {
		out[i] = o.m
	}
	return out
}

// memberRestore brings an archived agent of the channel back: its session out of the archive,
// in the channel again under its nick, woken as it was.
func (s *Server) memberRestore(w http.ResponseWriter, r *http.Request) {
	c := callerOf(r)
	ch, st, err := s.seeingChannel(c, r.PathValue("id"))
	if err != nil {
		s.error(w, err)
		return
	}
	if err := s.inChannel(c, ch); err != nil {
		s.error(w, err)
		return
	}
	if c.byAgent() {
		forbid(w, errors.New("an agent's ir may not change a channel's members"))
		return
	}
	member := r.PathValue("member")
	var a archivedMember
	id, ok := store.SessionOfMember(member)
	if v := s.st.Kept(archivedKey(ch, member)); !ok || v == "" || json.Unmarshal([]byte(v), &a) != nil {
		refuse(w, http.StatusUnprocessableEntity, "no_such_member", "not an agent this channel archived")
		return
	}
	if _, err := s.using(c, id); err != nil {
		s.error(w, err)
		return
	}
	if _, far := s.farOf(id); far {
		refuse(w, http.StatusUnprocessableEntity, "no_such_member", "another Iridium's agent: added again, not brought back")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := s.m.ArchiveTree(ctx, id, false); err != nil {
		s.error(w, err)
		return
	}
	if _, err := s.addAgent(ctx, c, ch, st, api.NewMember{Session: id, Nick: a.Nick, On: a.On}); err != nil {
		_ = s.m.ArchiveTree(ctx, id, true) // not back after all: archived as it was
		s.memberFault(w, err)
		return
	}
	if err := s.st.Keep(archivedKey(ch, member), ""); err != nil {
		s.logf("server: channel %s: forgetting %s as archived: %v", ch, member, err)
	}
	if m, ok := s.memberRow(ch, member); ok {
		s.tellMembers(c, ch, fmt.Sprintf("@%s 加入了频道", m.Nick), channel.Event{Type: "join", Member: m.Member, Nick: m.Nick, Name: s.agentName(id)})
	}
	out, err := s.membersOf(c, ch)
	if err != nil {
		s.fault(w, err)
		return
	}
	s.membersChanged()
	reply(w, http.StatusOK, out)
}
