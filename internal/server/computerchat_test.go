package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
	"github.com/kumoSleeping/iridium/internal/remote"
	"github.com/kumoSleeping/iridium/internal/satori"
)

// A person's ir at their own computer (kumo, 2026-12-03): the computer's own TOKEN acts as its
// owner, a login of ir_web, on the chat's routes alone: its messages are that login's; Satori's
// event stream opens by it too. A computer of nobody's is its executor's alone. Given to nobody,
// or removed, its TOKEN acts as no one and what it held open ends.
func TestComputerChatsAsOwner(t *testing.T) {
	t.Parallel()
	l := startWith(t, func(s *Server, _ config.Config, _ string) {
		s.Remote = &remote.Hub{Self: "host-hash"}
		s.WatchMachines()
	})
	l.want(200, "socket", "PUT", "/v1/internal/public", api.SetPublic{Origin: "https://ir.example.com"}, nil)
	var inv api.Invite
	l.want(200, "socket", "POST", "/v1/internal/invites", api.NewInvite{Name: "kumo"}, &inv)
	enter(l, inv.URL)
	kumo, ok := l.s.gate().Find("kumo")
	if !ok {
		t.Fatal("no login kumo")
	}
	if _, err := l.s.gate().CreateWebLogin("otae"); err != nil {
		t.Fatal(err)
	}
	pair := func(name, owner string) api.Token {
		t.Helper()
		if code, _, e := l.pairFrom("", api.PairRequest{Name: name, OS: "linux", Home: "/home/x", MachineID: name + "-hash"}); code != 200 {
			t.Fatalf("pair: %d %+v", code, e)
		}
		nd := l.pending()
		l.s.asks.take(nd.ID)
		tok, err := l.s.pairAllowed(nd, api.NeedAnswer{Allow: true}, owner)
		if err != nil {
			t.Fatal(err)
		}
		if err := l.s.st.SetMachine(tok.App.ID, mustJSON(keptComputer{Computer: api.Computer{OS: "linux", Home: "/home/x", Sep: "/", Agents: []api.ExecAgent{}}, MachineID: name + "-hash"})); err != nil {
			t.Fatal(err)
		}
		return *tok
	}
	mac := pair("mac", kumo.ID)
	pc := pair("pc", "")

	// Nobody's: its executor's alone, as before.
	for _, p := range []string{"/v1/meta", "/v1/channel.list"} {
		if code := l.do(pc.Token, "POST", p, map[string]any{}, nil); code != http.StatusForbidden {
			t.Errorf("%s by a computer of nobody's: %d", p, code)
		}
	}

	// kumo's: meta says kumo; a channel made, a message said, listed as kumo's.
	var m satori.Meta
	l.want(200, mac.Token, "POST", "/v1/meta", map[string]any{}, &m)
	if len(m.Logins) != 1 || m.Logins[0].User == nil || m.Logins[0].User.ID != kumo.ID {
		t.Fatalf("meta by kumo's computer: %+v", m)
	}
	ch := l.create(200, mac.Token, api.NewSession{Agent: "claude", Cwd: l.work})
	if code, _ := l.send(mac.Token, ch, api.Send{Text: "from the mac"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	var page struct{ Data []satori.Message }
	l.wantSat(200, mac.Token, "message.list", map[string]any{"channel_id": ch}, &page)
	if i := slices.IndexFunc(page.Data, func(m satori.Message) bool { return m.Content == "from the mac" }); i < 0 || page.Data[i].User == nil || page.Data[i].User.ID != kumo.ID {
		t.Fatalf("said as kumo: %+v", page.Data)
	}
	for _, p := range []string{"/v1/internal/sessions/" + ch, "/v1/internal/channels/" + ch + "/members", "/v1/internal/apps", "/v1/internal/roles", "/v1/internal/me"} {
		l.want(200, mac.Token, "GET", p, nil, nil)
	}
	// Not what the chat does not use, nor as another login.
	var e api.Error
	if code := l.do(mac.Token, "GET", "/v1/internal/needs", nil, &e); code != http.StatusForbidden || e.Code != "no_permission" {
		t.Errorf("needs by kumo's computer: %d %+v", code, e)
	}
	l.want(403, mac.Token, "PUT", "/v1/internal/public", api.SetPublic{}, nil)
	if code := l.doWith(mac.Token, "POST", "/v1/channel.list", map[string]any{}, nil, http.Header{HeaderLogin: {"otae"}}); code != http.StatusForbidden {
		t.Errorf("as another login: %d", code)
	}

	// Satori's events by its Authorization: READY as kumo. Given to nobody: the stream ends, its
	// TOKEN is its executor's again.
	identify := func() *satoriWS {
		t.Helper()
		w := l.satoriDial(http.Header{"Authorization": {"Bearer " + mac.Token}})
		w.send(satori.OpIdentify, satori.Identify{})
		var ready satori.Ready
		if op, err := w.read(&ready); op != satori.OpReady || err != nil || len(ready.Logins) != 1 || ready.Logins[0].User.ID != kumo.ID {
			t.Fatalf("READY: %d %v %+v", op, err, ready)
		}
		return w
	}
	ended := func(w *satoriWS) {
		t.Helper()
		for {
			var x any
			if _, err := w.read(&x); err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("the stream did not end")
				}
				return
			}
		}
	}
	w := identify()
	l.want(200, "socket", "PUT", "/v1/internal/apps/mac/owner", api.SetOwner{Clear: true}, nil)
	ended(w)
	l.want(403, mac.Token, "POST", "/v1/meta", map[string]any{}, nil)

	// kumo's again; removed: the stream ends, its TOKEN is no one's.
	l.want(200, "socket", "PUT", "/v1/internal/apps/mac/owner", api.SetOwner{Login: "kumo"}, nil)
	w = identify()
	l.want(200, "socket", "DELETE", "/v1/internal/apps/"+mac.App.ID, nil, nil)
	ended(w)
	l.want(401, mac.Token, "POST", "/v1/meta", map[string]any{}, nil)
}
