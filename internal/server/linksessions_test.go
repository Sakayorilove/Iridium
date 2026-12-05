package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/sessions"
)

// pairLink links a to b (a offers claude as login helper): b's app for a, once a has dialed b's
// sessions connection.
func pairLink(t *testing.T, a, b *live) *sessions.Remote {
	t.Helper()
	var made serverlink.View
	a.want(200, "socket", "POST", "/v1/internal/serverlinks", serverlink.NewLink{Name: "Bee", URL: b.base, As: "east",
		Offered: []serverlink.OfferState{{Login: "helper", Agent: api.AgentClaude}}}, &made)
	deadline := time.Now().Add(10 * time.Second)
	for {
		var ns api.Needs
		b.want(200, "socket", "GET", "/v1/internal/needs", nil, &ns)
		i := slices.IndexFunc(ns.Pending, func(n api.Need) bool { return n.Kind == api.NeedAppJoin && n.Name == "east" })
		if i >= 0 {
			b.want(200, "socket", "POST", "/v1/internal/needs/"+ns.Pending[i].ID, api.NeedAnswer{Allow: true}, nil)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no pairing need at B")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for {
		var apps api.Apps
		b.want(200, "socket", "GET", "/v1/internal/apps", nil, &apps)
		for _, x := range apps.Apps {
			if x.Type == "iridium" {
				if rm := b.s.far.Remote(x.ID); rm.Online() {
					return rm
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("A never served B its sessions")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// B asks A for a session of what A shares, and makes it one of its own Sessions: its state is
// A's, at A; what B sets is set there; its owner's settings are not B's to set.
func TestLinkSessions(t *testing.T) {
	t.Parallel()
	b, a := start(t), start(t)
	rm := pairLink(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := rm.Open(ctx, sessions.Open{Login: "nobody"}); !errors.Is(err, session.ErrBadRequest) {
		t.Fatalf("a login not shared: %v", err)
	}
	// What it may start with, asked of a: its kind's here (the fake agent lists none till probed).
	if _, err := rm.Choices(ctx, "helper"); err != nil {
		t.Fatalf("choices: %v", err)
	}
	if _, err := rm.Choices(ctx, "nobody"); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("choices of none: %v", err)
	}
	id, err := rm.Open(ctx, sessions.Open{Login: "helper", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}
	b.s.far.Put(id, rm.App)
	st, err := b.s.ss.State(id)
	if err != nil || st.Iridium != rm.App || st.Agent != api.AgentClaude || st.Effort != "low" {
		t.Fatalf("B's state of it: %+v %v", st, err)
	}
	if err := b.s.ss.SetEffort(ctx, id, "high"); err != nil {
		t.Fatal(err)
	}
	if st, _ := a.s.ss.State(id); st.Effort != "high" {
		t.Fatalf("set at A: %q", st.Effort)
	}
	if err := b.s.ss.SetMode(ctx, id, "plan"); err == nil {
		t.Fatal("B set A's mode")
	}
	// None of A's own: as if there were none.
	own, err := a.s.m.Create(ctx, api.NewSession{Agent: api.AgentClaude, Cwd: t.TempDir()}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	b.s.far.Put(own, rm.App)
	if _, err := b.s.ss.State(own); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("A's own session seen from B: %v", err)
	}
	// Its page's state at B is A's, as it changes there.
	b.s.far.Drop(own)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var got api.SessionState
		b.want(200, "socket", "GET", "/v1/internal/sessions/"+id, nil, &got)
		if got.Effort == "high" && got.Iridium == rm.App {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("B's page: %+v", got)
		}
	}
}

// Another Iridium's agent added to a channel here: its session made there and none here; called,
// it answers in the channel as an agent of this one's does; out of every channel, that Iridium
// is told it is done with.
func TestFarMember(t *testing.T) {
	t.Parallel()
	b, a := start(t), start(t)
	rm := pairLink(t, a, b)
	ch := b.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: b.work, Text: "first"})
	b.waitReply("web", ch, "ok: first")
	own := b.agentOf(ch)
	var ms api.ChannelMembers
	b.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: "link", App: rm.App, Login: "helper"}, &ms)
	i := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return m.Session != "" && m.Session != own })
	if i < 0 {
		t.Fatalf("members: %+v", ms.Members)
	}
	far, nick := ms.Members[i].Session, ms.Members[i].Call
	if ms.Members[i].Iridium != rm.App {
		t.Fatalf("not at A: %+v", ms.Members[i])
	}
	if _, err := b.s.m.State(far); err == nil {
		t.Fatal("a session of B's own behind it")
	}
	if r, ok := b.s.farOf(far); !ok || r.App != rm.App || r.Login != "helper" {
		t.Fatalf("not kept as A's: %+v", r)
	}
	if _, err := a.s.m.State(far); err != nil {
		t.Fatalf("none at A: %v", err)
	}
	// A keeps B's call as its own too: the turn that took it is B's (route.Call.Ir).
	turns := make(chan string, 4)
	a.s.ss.Watch(func(n session.Notice) {
		if n.Session == far && n.Kind == session.NoticeTaken {
			turns <- n.Turn
		}
	})
	b.send("web", ch, api.Send{Text: "@" + nick + " ping"})
	b.waitSaid("web", ch, "@"+nick, "ok:", "ping")
	cs, err := a.s.st.TurnCalls(far, <-turns)
	if err != nil || len(cs) != 1 || cs[0].Ir == "" || cs[0].Channel != ch || cs[0].Seq == 0 {
		t.Fatalf("A's call: %+v %v", cs, err)
	}
	if ls := a.s.links.List(); len(ls) != 1 || cs[0].Ir != ls[0].ID {
		t.Fatalf("not B's link: %q", cs[0].Ir)
	}
	// A file it names is asked of A, never looked for here.
	b.want(422, "web", "GET", "/v1/internal/sessions/"+far+"/files/nope", nil, nil)
	// Out of the channel: A is told, and it is forgotten here.
	b.want(200, "web", "DELETE", "/v1/internal/channels/"+ch+"/members/agent:"+far, nil, nil)
	if b.s.far.Far(far) != "" {
		t.Fatal("still routed there")
	}
	if a.s.st.Kept("driven:"+far) != "" {
		t.Fatal("A still runs it for B")
	}
}

// A session B named by its own ID before 0.2.108 goes on by that ID: B asks A to carry it on
// (pending), and A takes the ID for the one it made for it then, both ways.
func TestFarAlias(t *testing.T) {
	t.Parallel()
	b, a := start(t), start(t)
	rm := pairLink(t, a, b)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	y, err := rm.Open(ctx, sessions.Open{Login: "helper"})
	if err != nil {
		t.Fatal(err)
	}
	whose, _, _ := strings.Cut(a.s.st.Kept(session.DrivenKey+y), "/")
	const x = "0a0a0a0a-1111-2222-3333-444444444444"
	a.s.st.Keep(drivesKey(whose, x), y)
	a.s.st.Keep(session.DrivenKey+y, whose+"/"+x)
	if err := b.s.keepFar(x, farRow{App: rm.App, Login: "helper", Pending: true}); err != nil {
		t.Fatal(err)
	}
	b.s.openPending(rm)
	if r, _ := b.s.farOf(x); r.Pending {
		t.Fatal("still pending")
	}
	if err := b.s.ss.SetEffort(ctx, x, "max"); err != nil {
		t.Fatal(err)
	}
	if st, _ := a.s.ss.State(y); st.Effort != "max" {
		t.Fatalf("at A: %q", st.Effort)
	}
	if st, err := b.s.ss.State(x); err != nil || st.ID != x || st.Effort != "max" {
		t.Fatalf("at B: %+v %v", st, err)
	}
	// One A never ran for it is not carried on anew.
	if _, err := rm.Open(ctx, sessions.Open{Login: "helper", Resume: "nope", Only: true}); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("made anew: %v", err)
	}
}

// The apps with a session pending are known without a read: loaded, kept, and unmarked once none
// of theirs is pending.
func TestFarPending(t *testing.T) {
	t.Parallel()
	b := start(t)
	b.s.st.Keep(farPrefix+"p1", `{"app":"east","login":"helper","pending":true}`)
	b.s.st.Keep(farPrefix+"p2", `{"app":"west","login":"helper"}`)
	b.s.loadFar()
	if !b.s.farPending.apps["east"] || b.s.farPending.apps["west"] {
		t.Fatalf("loaded: %v", b.s.farPending.apps)
	}
	// Its Iridium not connected: still pending, so still marked.
	b.s.openPending(b.s.far.Remote("east"))
	if !b.s.farPending.apps["east"] {
		t.Fatal("unmarked while pending")
	}
	if err := b.s.keepFar("p1", farRow{App: "east", Login: "helper"}); err != nil {
		t.Fatal(err)
	}
	b.s.openPending(b.s.far.Remote("east"))
	if b.s.farPending.apps["east"] {
		t.Fatal("marked with none pending")
	}
	if err := b.s.keepFar("p2", farRow{App: "west", Login: "helper", Pending: true}); err != nil {
		t.Fatal(err)
	}
	if !b.s.farPending.apps["west"] {
		t.Fatal("not marked as kept")
	}
}

// An agent run here for another Iridium (B), in a turn B called: its ir is B's, as an agent of
// B's own is, in B's channels it is a member of; another Iridium's TOKEN names only its own.
func TestFarAgentIr(t *testing.T) {
	t.Parallel()
	b, a := start(t), start(t)
	rm := pairLink(t, a, b)
	ch := b.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: b.work, Text: "first"})
	b.waitReply("web", ch, "ok: first")
	own := b.agentOf(ch)
	var ms api.ChannelMembers
	b.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: "link", App: rm.App, Login: "helper"}, &ms)
	i := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return m.Iridium == rm.App })
	if i < 0 {
		t.Fatalf("members: %+v", ms.Members)
	}
	far, nick := ms.Members[i].Session, ms.Members[i].Call
	// Out of a turn of B's: here, where B's channel is none.
	a.wantSat(422, "agent-in:"+far, "message.create", map[string]any{"channel_id": ch, "content": "lost"}, nil)
	b.send("web", ch, api.Send{Text: "@" + nick + " HOLD"})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if c, ok := a.s.route.Working(far); ok && c.Ir != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("A keeps no call of B's for its turn")
		}
	}
	var sent []map[string]any
	a.wantSat(200, "agent-in:"+far, "message.create", map[string]any{"channel_id": ch, "content": "from its ir"}, &sent)
	b.waitSaid("web", ch, "@"+b.s.ch.Shown(far), "from its ir") // its model's name, as A tells it now
	// What it reads is B's channel too.
	var page struct {
		Data []struct {
			Content string `json:"content"`
		} `json:"data"`
	}
	a.wantSat(200, "agent-in:"+far, "message.list", map[string]any{"channel_id": ch}, &page)
	if !slices.ContainsFunc(page.Data, func(m struct {
		Content string `json:"content"`
	}) bool {
		return strings.Contains(m.Content, "from its ir")
	}) {
		t.Fatalf("read at A: %+v", page.Data)
	}
	// What it asks of itself is B's too: its channels there.
	var self api.Self
	a.want(200, "agent-in:"+far, "GET", "/v1/internal/self", nil, &self)
	if !slices.ContainsFunc(self.Channels, func(m api.MeChannel) bool { return m.Channel == ch }) {
		t.Fatalf("its self at A: %+v", self.Channels)
	}
	// B tells it it has ir: A sends it on (Hello.Gives).
	if !(relayHost{b.s}).HasIR(far) {
		t.Error("B takes the agent A runs for it as one with no ir")
	}
	// A's TOKEN at B names no session but one B keeps as A's.
	hdr := http.Header{HeaderSession: {own}}
	var tok string
	for _, x := range a.s.links.Tokens() {
		tok = x
	}
	if !strings.HasPrefix(tok, "ir_") {
		t.Fatal("no TOKEN of A's for B")
	}
	if code := b.doWith(tok, "POST", "/v1/message.create", map[string]any{"channel_id": ch, "content": "forged"}, nil, hdr); code == 200 {
		t.Fatal("A spoke as B's own agent")
	}
}

// A turn of a session run here for another Iridium (B) is B's use: counted to B (the link, B
// being no app here), whose call it was at B under it, both named; never "link", never this
// one's own (docs/link.md "用量").
func TestFarUsageCounted(t *testing.T) {
	t.Parallel()
	b := start(t)
	var srv *Server
	s, cfg, work := setupWith(t, func(o *session.Options) {
		o.Owner = func(id string) (string, string) { return srv.Owner(id) }
	})
	srv = s
	a := serveLive(t, s, cfg, work, nil)
	rm := pairLink(t, a, b)
	ch := b.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: b.work, Text: "first"})
	b.waitReply("web", ch, "ok: first")
	var ms api.ChannelMembers
	b.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: "link", App: rm.App, Login: "helper"}, &ms)
	i := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return m.Iridium == rm.App })
	if i < 0 {
		t.Fatalf("members: %+v", ms.Members)
	}
	far, nick := ms.Members[i].Session, ms.Members[i].Call
	b.send("web", ch, api.Send{Text: "@" + nick + " ping"})
	b.waitSaid("web", ch, "@"+nick, "ok:", "ping")
	whose := a.s.drivenFor(far)
	if ls := a.s.links.List(); len(ls) != 1 || whose != "link:"+ls[0].ID {
		t.Fatalf("run for %q", whose)
	}
	var u api.Usage
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		a.want(200, "socket", "GET", "/v1/internal/usage", nil, &u)
		if len(u.Rows) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no usage at A")
		}
	}
	for _, r := range u.Rows {
		if r.Via != whose || r.Terminal != whose+"/local" {
			t.Fatalf("row: %+v", r)
		}
	}
	if w := u.Terminals[whose]; w.Name != "Bee" || w.Type != linkAppType {
		t.Fatalf("B: %+v", w)
	}
	if w := u.Terminals[whose+"/local"]; w.Name == "" || w.App != whose {
		t.Fatalf("its caller: %+v", w)
	}
}
