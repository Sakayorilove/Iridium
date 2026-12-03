package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/remote"
	"github.com/kumoSleeping/iridium/internal/remote/executor"
	"github.com/kumoSleeping/iridium/internal/remote/wire"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// A computer joined here that runs an Iridium of its own (kumo, 2026-12-03): its executor says
// iridium.roles while that Iridium answers at its socket; the computer's roles are listed for it
// (those that run there, with an agent it offers), faces and personas with them. One added to a
// channel runs there as it says, its name the nick, its persona and its face the new member's. A
// computer with no Iridium of its own lists none and takes no remote role.
func TestRemoteRoles(t *testing.T) {
	t.Parallel()
	hub := &remote.Hub{}
	s, cfg, work := setupWith(t, func(o *session.Options) { o.Remote = hub })
	l := serveLive(t, s, cfg, work, nil)
	l.s.Remote = hub
	l.s.WatchMachines()
	// The other computer's own Iridium, with its roles: one there, one kept for another of its
	// computers, one of an agent the computer does not offer here.
	there := start(t)
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range 64 {
		img.Set(i%8, i/8, color.RGBA{200, 40, 90, 255})
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	face := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	var fable api.Role
	there.want(200, "socket", "POST", "/v1/internal/roles", api.NewRole{Role: api.Role{Name: "Fable", Agent: api.AgentClaude, Model: "haiku", Persona: "A maid of few words.", Avatar: face}}, &fable)
	there.want(200, "socket", "POST", "/v1/internal/roles", api.NewRole{Role: api.Role{Name: "Far", Agent: api.AgentClaude, Machine: "elsewhere"}}, nil)
	there.want(200, "socket", "POST", "/v1/internal/roles", api.NewRole{Role: api.Role{Name: "Coder", Agent: api.AgentCodex}}, nil)

	// Its agents' homes and logins in temp dirs (the fake Claude writes its transcript under
	// CLAUDE_CONFIG_DIR).
	states := t.TempDir()
	env := append(os.Environ(), "CLAUDE_CONFIG_DIR="+filepath.Join(states, "claude"), "HOME="+states)
	join := func(name, iridium string) string {
		t.Helper()
		tok := l.newApp(name)
		exe, err := executor.New(executor.Options{URL: "ws" + strings.TrimPrefix(l.base, "http") + "/v1/internal/exec", Token: tok.Token, State: filepath.Join(states, name), Logf: t.Logf, Env: env,
			Agents: []wire.AgentInfo{{Agent: "claude", Version: "2.1.318", Argv: []string{cfg.Programs["claude"]}}}, Iridium: iridium})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { _ = exe.Run(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done; exe.Close() })
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if c := l.s.computerOf(tok.App.ID); c != nil && len(c.Agents) > 0 {
				if _, ok := hub.Machine(tok.App.ID).Hello(); ok {
					return tok.App.ID
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not connect", name)
			}
		}
	}
	box := join("box", there.cfg.SocketPath())
	bare := join("bare", "")
	// One whose Iridium is not there: none said.
	gone := join("gone", filepath.Join(states, "no.sock"))

	// One whose Iridium comes up after it connected (started with it, in one process): its roles
	// said once it answers (kumo, 2026-12-03: Otae-1's never were).
	t.Cleanup(executor.SetRolesLook(50 * time.Millisecond))
	lateSock := filepath.Join(states, "late.sock")
	late := join("late", lateSock)
	if hub.Machine(late).Has(wire.CapRoles) {
		t.Fatal("late: roles said before its Iridium is there")
	}
	if err := os.Symlink(there.cfg.SocketPath(), lateSock); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); !hub.Machine(late).Has(wire.CapRoles); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("late: its roles never said once its Iridium answered")
		}
	}

	// Said in the caps, and so in the computers' list.
	if !hub.Machine(box).Has(wire.CapRoles) || hub.Machine(bare).Has(wire.CapRoles) || hub.Machine(gone).Has(wire.CapRoles) {
		t.Fatalf("caps: box %v, bare %v, gone %v", hub.Machine(box).Caps(), hub.Machine(bare).Caps(), hub.Machine(gone).Caps())
	}
	if !l.s.computerOf(box).Roles || l.s.computerOf(bare).Roles {
		t.Errorf("the computers' roles flag: box %v, bare %v", l.s.computerOf(box).Roles, l.s.computerOf(bare).Roles)
	}

	// Listed: Fable alone (Far is another computer's there, Coder's agent not offered here), its
	// face a data: URL, its persona, at box.
	var rs []api.Role
	l.want(200, "web", "GET", "/v1/internal/computers/"+box+"/roles", nil, &rs)
	if len(rs) != 1 || rs[0].ID != fable.ID || rs[0].Name != "Fable" || rs[0].Agent != api.AgentClaude || rs[0].Model != "haiku" ||
		rs[0].Persona != "A maid of few words." || rs[0].Machine != box || !strings.HasPrefix(rs[0].Avatar, "data:image/") {
		t.Fatalf("box's roles: %+v", rs)
	}
	// By its name too; none of a computer with no Iridium of its own, nor of one not there.
	l.want(200, "web", "GET", "/v1/internal/computers/box/roles", nil, &rs)
	if len(rs) != 1 {
		t.Errorf("by name: %+v", rs)
	}
	for _, c := range []string{bare, gone, "nowhere"} {
		l.want(200, "web", "GET", "/v1/internal/computers/"+c+"/roles", nil, &rs)
		if len(rs) != 0 {
			t.Errorf("%s's roles: %+v", c, rs)
		}
	}

	// Added to a channel: started at box as the role says, its name, persona and face brought.
	ch := l.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: l.work})
	far := filepath.Join(states, "work")
	os.MkdirAll(far, 0o700)
	var ms api.ChannelMembers
	l.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{RemoteRole: fable.ID, Machine: box, Cwd: far}, &ms)
	i := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return m.Nick == "Fable" })
	if i < 0 {
		t.Fatalf("Fable not in: %+v", ms.Members)
	}
	id := ms.Members[i].Session
	st, err := l.s.m.State(id)
	if err != nil {
		t.Fatal(err)
	}
	if st.Agent != api.AgentClaude || st.Machine != box || cmp.Or(st.Pick, st.Model) != "haiku" {
		t.Errorf("started as: agent %s machine %q model %q pick %q", st.Agent, st.Machine, st.Model, st.Pick)
	}
	// Its process there, at box.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if units, _ := hub.Machine(box).Launcher().List(context.Background(), ""); len(units) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing started at box")
		}
	}
	if p := l.s.st.Profile(store.ChannelProfileKey(id)); p.Persona != "A maid of few words." {
		t.Errorf("its persona: %q", p.Persona)
	}
	if b, _, ok, _ := l.s.st.Avatar(store.ChannelProfileKey(id)); !ok || len(b) == 0 {
		t.Errorf("no face of its own")
	}
	if a := l.s.AgentAvatar(id); a == "" {
		t.Errorf("drawn with no face")
	}
	// Again: a nick of its own, the role's name being taken.
	l.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{RemoteRole: fable.ID, Machine: box, Cwd: far}, &ms)
	if n := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return strings.HasPrefix(m.Nick, "Fable-") }); n < 0 {
		t.Errorf("the second Fable: %+v", ms.Members)
	}
	// channel.create takes one too.
	own := l.create(200, "web", api.NewSession{RemoteRole: fable.ID, Machine: box, Cwd: far})
	if st, err := l.s.m.State(own); err != nil || st.Agent != api.AgentClaude || st.Machine != box || !strings.HasPrefix(l.s.ch.Nick(own), "Fable") ||
		l.s.st.Profile(store.ChannelProfileKey(own)).Persona != "A maid of few words." {
		t.Errorf("channel.create as Fable: %+v %v, nick %q", st, err, l.s.ch.Nick(own))
	}
	// Not a role there, not with a role here, not at a computer with no Iridium of its own.
	l.want(400, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{RemoteRole: "nope", Machine: box, Cwd: far}, nil)
	l.want(400, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{RemoteRole: fable.ID, Machine: bare, Cwd: far}, nil)
}
