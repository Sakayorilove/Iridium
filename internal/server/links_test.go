package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
)

func init() { serverlink.PairEvery = 30 * time.Millisecond }

// A link made with no TOKEN pairs at B (docs/link.md "建立"): this Iridium asks B's pairing route
// by its name, both show the code, and a person at B allowing it once gives the TOKEN and
// approves the offered logins with it. Denied, it stays so till asked again.
func TestServerLinkPairs(t *testing.T) {
	t.Parallel()
	b, a := start(t), start(t)
	views := func() []serverlink.View {
		t.Helper()
		var vs []serverlink.View
		a.want(200, "socket", "GET", "/v1/internal/serverlinks", nil, &vs)
		return vs
	}
	// The link's view once ok says so of it, and B's pairing need by then.
	until := func(id, what string, ok func(v serverlink.View) bool) serverlink.View {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			for _, v := range views() {
				if v.ID == id && ok(v) {
					return v
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, views())
			}
		}
	}
	pairNeed := func(name string) api.Need {
		t.Helper()
		var ns api.Needs
		b.want(200, "socket", "GET", "/v1/internal/needs", nil, &ns)
		for _, n := range ns.Pending {
			if n.Kind == api.NeedAppJoin && n.Name == name {
				return n
			}
		}
		t.Fatalf("no pairing need for %s at B: %+v", name, ns)
		return api.Need{}
	}
	var made serverlink.View
	a.want(200, "socket", "POST", "/v1/internal/serverlinks", serverlink.NewLink{Name: "Bee", URL: b.base, As: "east",
		Offered: []serverlink.OfferState{{Login: "helper", Agent: api.AgentClaude}, {Login: "second", Agent: api.AgentClaude}}}, &made)
	v := until(made.ID, "no code", func(v serverlink.View) bool { return v.Pairing == "pending" && v.Code != "" })
	nd := pairNeed("east")
	if nd.Code != v.Code || nd.Pair == nil || nd.Pair.Type != "iridium" || len(nd.Pair.Logins) != 2 || nd.Pair.Logins[0].ID != "helper" {
		t.Fatalf("B's need %+v (pair %+v), A shows %s", nd, nd.Pair, v.Code)
	}
	b.want(200, "socket", "POST", "/v1/internal/needs/"+nd.ID, api.NeedAnswer{Allow: true}, nil)
	v = until(made.ID, "not linked", func(v serverlink.View) bool {
		return v.Connected && v.Pairing == "" && v.Offered[0].State == "ok" && v.Offered[1].State == "ok"
	})
	if v.Code != "" {
		t.Fatalf("a paired link still shows a code: %+v", v)
	}
	// No login waits at B: they came approved with the pairing.
	var ns api.Needs
	b.want(200, "socket", "GET", "/v1/internal/needs", nil, &ns)
	if len(ns.Pending) != 0 {
		t.Fatalf("needs left at B: %+v", ns.Pending)
	}
	var apps api.Apps
	b.want(200, "socket", "GET", "/v1/internal/apps", nil, &apps)
	if !slices.ContainsFunc(apps.Apps, func(x api.App) bool { return x.Name == "east" && x.Type == "iridium" }) {
		t.Fatalf("B's apps: %+v", apps.Apps)
	}
	// The TOKEN is kept, never listed.
	raw, _ := json.Marshal(views())
	if tok := a.s.links.Tokens()[made.ID]; tok == "" || strings.Contains(string(raw), tok) {
		t.Fatalf("TOKEN kept %v, listed: %s", tok != "", raw)
	}

	// Another, denied at B: it stays denied; asked again, a new code waits.
	var two serverlink.View
	a.want(200, "socket", "POST", "/v1/internal/serverlinks", serverlink.NewLink{URL: b.base, As: "west",
		Offered: []serverlink.OfferState{{Login: "helper", Agent: api.AgentClaude}}}, &two)
	v = until(two.ID, "no code", func(v serverlink.View) bool { return v.Pairing == "pending" && v.Code != "" })
	first := v.Code
	a.want(400, "socket", "POST", "/v1/internal/serverlinks/"+two.ID+"/pair", nil, nil)
	b.want(200, "socket", "POST", "/v1/internal/needs/"+pairNeed("west").ID, api.NeedAnswer{Allow: false}, nil)
	until(two.ID, "not denied", func(v serverlink.View) bool { return v.Pairing == "denied" && v.Code == "" && !v.Connected })
	a.want(200, "socket", "POST", "/v1/internal/serverlinks/"+two.ID+"/pair", nil, nil)
	v = until(two.ID, "no new code", func(v serverlink.View) bool { return v.Pairing == "pending" && v.Code != "" })
	if nd := pairNeed("west"); nd.Code != v.Code {
		t.Fatalf("asked again: B's code %s, A's %s (first %s)", nd.Code, v.Code, first)
	}
	a.want(200, "socket", "DELETE", "/v1/internal/serverlinks/"+two.ID, nil, nil)
}

// What the other Iridium is called is each side's to choose (docs/link.md "名字"): A names B as
// it makes the link, B names A as it allows it; a name the gate refuses is refused before
// anything is made, as bad_name. Neither pushes its own name over the other's choice.
func TestServerLinkNames(t *testing.T) {
	t.Parallel()
	b, a := start(t), start(t)
	// Faces on both: each is carried over once connected, after where a name once was.
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	for _, x := range []*live{a, b} {
		if err := x.s.st.PutAvatar(serverFaceKey, img.Bytes(), "1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := a.s.gate().CreateApp("Taken", "bot"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.s.gate().CreateApp("Taken", "bot"); err != nil {
		t.Fatal(err)
	}
	refused := func(l *live, path string, body any, why string) {
		t.Helper()
		var e api.Error
		l.want(422, "socket", "POST", path, body, &e)
		if e.Code != "bad_name" || e.NameError != why {
			t.Fatalf("%s: %+v, want bad_name %s", path, e, why)
		}
	}
	offer := []serverlink.OfferState{{Login: "helper", Agent: api.AgentClaude}}
	refused(a, "/v1/internal/serverlinks", serverlink.NewLink{Name: "a/b", URL: b.base, Offered: offer}, "invalid")
	refused(a, "/v1/internal/serverlinks", serverlink.NewLink{Name: "taken", URL: b.base, Offered: offer}, "taken")
	var vs []serverlink.View
	if a.want(200, "socket", "GET", "/v1/internal/serverlinks", nil, &vs); len(vs) != 0 {
		t.Fatalf("a link made with a name refused: %+v", vs)
	}

	var made serverlink.View
	a.want(200, "socket", "POST", "/v1/internal/serverlinks", serverlink.NewLink{Name: " Westside ", URL: b.base, As: "east", Offered: offer}, &made)
	var nd api.Need
	for deadline := time.Now().Add(10 * time.Second); nd.ID == ""; time.Sleep(20 * time.Millisecond) {
		var ns api.Needs
		b.want(200, "socket", "GET", "/v1/internal/needs", nil, &ns)
		if i := slices.IndexFunc(ns.Pending, func(n api.Need) bool { return n.Kind == api.NeedAppJoin && n.Name == "east" }); i >= 0 {
			nd = ns.Pending[i]
		}
		if time.Now().After(deadline) {
			t.Fatal("no pairing need at B")
		}
	}
	refused(b, "/v1/internal/needs/"+nd.ID, api.NeedAnswer{Allow: true, Name: "a/b"}, "invalid")
	refused(b, "/v1/internal/needs/"+nd.ID, api.NeedAnswer{Allow: true, Name: "TAKEN"}, "taken")
	b.want(200, "socket", "POST", "/v1/internal/needs/"+nd.ID, api.NeedAnswer{Allow: true, Name: "Eastside"}, nil)

	// Each side's app for the other: by the name chosen there, its face carried over (so a name
	// once pushed would have come before it).
	appBy := func(l *live, name string) (api.App, bool) {
		var apps api.Apps
		l.want(200, "socket", "GET", "/v1/internal/apps", nil, &apps)
		for _, x := range apps.Apps {
			if x.Type == "iridium" {
				return x, x.Avatar != ""
			}
		}
		return api.App{}, false
	}
	for _, side := range []struct {
		l    *live
		name string
	}{{a, "Westside"}, {b, "Eastside"}} {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			x, faced := appBy(side.l, side.name)
			if faced {
				if x.Name != side.name {
					t.Fatalf("the other Iridium is %q here, want %q", x.Name, side.name)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the other Iridium never an app with its face here: %+v", x)
			}
		}
	}
	// A's list says B by its app's name, renamed here too.
	var app api.App
	app, _ = appBy(a, "")
	if code := a.doWith("socket", "PUT", "/v1/internal/apps/"+app.ID+"/profile", map[string]string{"name": "Far"}, nil,
		http.Header{"Content-Type": {"application/json"}}); code != 200 {
		t.Fatalf("renamed: %d", code)
	}
	a.want(200, "socket", "GET", "/v1/internal/serverlinks", nil, &vs)
	if len(vs) != 1 || vs[0].ID != made.ID || vs[0].Name != "Far" || vs[0].App != app.ID {
		t.Fatalf("A's links: %+v", vs)
	}
}
