package server

import (
	"slices"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// models are the models of u's rows.
func models(u api.Usage) []string {
	var out []string
	for _, r := range u.Rows {
		out = append(out, r.Model)
	}
	slices.Sort(out)
	return out
}

// The usage where a session another Iridium runs is (its quota bars held down, kumo
// 2026-12-06: this Iridium's showed): asked of that Iridium through Sessions, the turns of the
// sessions it runs for this one there, none of its own; never this Iridium's.
func TestFarUsageWhere(t *testing.T) {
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
	far := ms.Members[i].Session
	aOwn, err := a.s.m.Create(t.Context(), api.NewSession{Agent: api.AgentClaude, Cwd: a.work}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	for _, u := range []struct {
		st *store.Store
		u  store.Usage
	}{
		{a.s.st, store.Usage{At: now, Terminal: "local", Session: far, Agent: "claude", Model: "far-model", Input: 5}},
		{a.s.st, store.Usage{At: now, Terminal: "local", Session: aOwn, Agent: "claude", Model: "a-own-model", Input: 7}},
		{b.s.st, store.Usage{At: now, Terminal: "local", Session: own, Agent: "claude", Model: "b-own-model", Input: 9}},
	} {
		if err := u.st.AddUsage(u.u); err != nil {
			t.Fatal(err)
		}
	}
	var there api.Usage
	b.want(200, "web", "GET", "/v1/internal/usage?days=7&session="+far, nil, &there)
	if got := models(there); !slices.Equal(got, []string{"far-model"}) || len(there.Days) != 7 || there.Rows[0].Input != 5 {
		t.Fatalf("at A, for B: %+v", there)
	}
	// By hour too, as the window's 1 天 asks.
	b.want(200, "web", "GET", "/v1/internal/usage?days=1&by=hour&session="+far, nil, &there)
	if len(there.Days) != 24 || !slices.Equal(models(there), []string{"far-model"}) {
		t.Fatalf("at A by hour: %+v", there)
	}
	// B's own, here as before: none of A's.
	var here api.Usage
	b.want(200, "web", "GET", "/v1/internal/usage", nil, &here)
	if got := models(here); slices.Contains(got, "far-model") || !slices.Contains(got, "b-own-model") {
		t.Fatalf("B's own: %v", got)
	}
	// Not one who manages, no such session, a bucket A does not give.
	b.want(403, b.newApp("bot").Token, "GET", "/v1/internal/usage?session="+far, nil, nil)
	b.want(404, "web", "GET", "/v1/internal/usage?session=nope", nil, nil)
	b.want(400, "web", "GET", "/v1/internal/usage?by=channel&session="+far, nil, nil)
}

// The usage where a session at another computer is: that computer's turns, through the same
// seam (Sessions.Usage, this Iridium's own), as machine= has them.
func TestComputerSessionUsage(t *testing.T) {
	t.Parallel()
	const id = "22222222-0000-0000-0000-000000000001"
	s, cfg, work := setupWith(t, func(o *session.Options) {
		holdDir(t, o.Config.StatePath(), id, `{"id":"`+id+`","agent":"claude","cwd":"/x","created":1,"machine":"pc-1"}`, map[string]string{})
	})
	l := serveLive(t, s, cfg, work, nil)
	if at, ok := l.s.ss.Where(id); !ok || at.Machine != "pc-1" {
		t.Fatalf("not at pc-1: %+v %v", at, ok)
	}
	now := time.Now().UnixMilli()
	for _, u := range []store.Usage{
		{At: now, Terminal: "local", Session: id, Machine: "pc-1", Agent: "claude", Model: "at-pc", Input: 3},
		{At: now, Terminal: "local", Session: "other", Machine: "pc-1", Agent: "claude", Model: "also-at-pc", Input: 4},
		{At: now, Terminal: "local", Session: "here", Agent: "claude", Model: "here-model", Input: 5},
	} {
		if err := l.s.st.AddUsage(u); err != nil {
			t.Fatal(err)
		}
	}
	var at api.Usage
	l.want(200, "web", "GET", "/v1/internal/usage?session="+id, nil, &at)
	if got := models(at); !slices.Equal(got, []string{"also-at-pc", "at-pc"}) {
		t.Fatalf("at its computer: %v", got)
	}
}
