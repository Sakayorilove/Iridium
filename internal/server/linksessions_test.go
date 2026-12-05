package server

import (
	"context"
	"errors"
	"slices"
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
	a.want(200, "socket", "POST", "/v1/internal/serverlinks", serverlink.NewLink{Name: "B", URL: b.base, As: "east",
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
	id, err := rm.Open(ctx, sessions.Open{Login: "helper", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}
	b.s.far.Put(id, rm.App)
	st, err := b.s.ss.State(id)
	if err != nil || st.Machine != rm.App || st.Agent != api.AgentClaude || st.Effort != "low" {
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
		if got.Effort == "high" && got.Machine == rm.App {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("B's page: %+v", got)
		}
	}
}
