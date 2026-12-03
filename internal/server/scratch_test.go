package server

import (
	"context"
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
)

// Started with no folder chosen (kumo, 2026-12-03): in the computer's scratch folder, ~/Iridium,
// made there as it is first wanted. An agent added at another computer than the channel's with
// no folder: that computer's (through its executor's fs.mkdir); one added here ("host") to a
// channel at another computer: this computer's; a channel made with no folder: this computer's.
// A folder said is kept, and the channel's own computer still means the channel's folder.
func TestScratchFolder(t *testing.T) {
	t.Parallel()
	hub := &remote.Hub{}
	s, cfg, work := setupWith(t, func(o *session.Options) { o.Remote = hub })
	l := serveLive(t, s, cfg, work, nil)
	l.s.Remote = hub
	l.s.WatchMachines()
	states := t.TempDir()
	home := filepath.Join(states, "home") // the other computer's
	os.MkdirAll(home, 0o700)
	env := append(os.Environ(), "CLAUDE_CONFIG_DIR="+filepath.Join(states, "claude"), "HOME="+home)
	tok := l.newApp("box")
	exe, err := executor.New(executor.Options{URL: "ws" + strings.TrimPrefix(l.base, "http") + "/v1/internal/exec", Token: tok.Token, State: filepath.Join(states, "state"), Home: home, Logf: t.Logf, Env: env,
		Agents: []wire.AgentInfo{{Agent: "claude", Version: "2.1.318", Argv: []string{cfg.Programs["claude"]}}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = exe.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done; exe.Close() })
	box := tok.App.ID
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if c := l.s.computerOf(box); c != nil && len(c.Agents) > 0 {
			if _, ok := hub.Machine(box).Hello(); ok {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("box did not connect")
		}
	}
	isDir := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	}
	cwdOf := func(ms api.ChannelMembers, nick string) string {
		i := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return m.Nick == nick })
		if i < 0 {
			t.Fatalf("%s not in: %+v", nick, ms.Members)
		}
		return ms.Members[i].Cwd
	}

	// At box, no folder: box's ~/Iridium, made there.
	there := filepath.Join(home, api.ScratchDir)
	if isDir(there) {
		t.Fatal("made before it was wanted")
	}
	ch := l.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: l.work})
	var ms api.ChannelMembers
	l.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: api.AgentClaude, Nick: "far", Machine: box}, &ms)
	if got := cwdOf(ms, "far"); got != there || !isDir(there) {
		t.Errorf("at box: in %q (made: %v), want %q", got, isDir(there), there)
	}
	// Again: it is there, nothing refused.
	l.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: api.AgentClaude, Nick: "far2", Machine: box}, &ms)
	if got := cwdOf(ms, "far2"); got != there {
		t.Errorf("at box again: %q", got)
	}
	// Here, the channel's own computer: the channel's folder, "host" or none.
	l.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: api.AgentClaude, Nick: "near", Machine: "host"}, &ms)
	l.want(200, "web", "POST", "/v1/internal/channels/"+ch+"/members", api.NewMember{Agent: api.AgentClaude, Nick: "near2"}, &ms)
	if a, b := cwdOf(ms, "near"), cwdOf(ms, "near2"); a != l.work || b != l.work {
		t.Errorf("at the channel's computer: %q, %q, want %q", a, b, l.work)
	}

	// A channel made here with no folder: this computer's ~/Iridium, made.
	here := filepath.Join(l.s.Home, api.ScratchDir)
	if isDir(here) {
		t.Fatal("made here before it was wanted")
	}
	bare := l.create(200, "web", api.NewSession{})
	if st, err := l.s.m.State(bare); err != nil || st.Cwd != here || st.Machine != "" || !isDir(here) {
		t.Fatalf("a channel with no folder: %+v %v", st, err)
	}
	// A channel at box; one added "host" with no folder: this computer's.
	far := l.create(200, "web", api.NewSession{Machine: box, Cwd: home})
	l.want(200, "web", "POST", "/v1/internal/channels/"+far+"/members", api.NewMember{Agent: api.AgentClaude, Nick: "back", Machine: "host"}, &ms)
	i := slices.IndexFunc(ms.Members, func(m api.ChannelMember) bool { return m.Nick == "back" })
	if i < 0 || ms.Members[i].Cwd != here || ms.Members[i].Machine != "" {
		t.Errorf("here from a channel at box: %+v", ms.Members)
	}
	// A folder said is the folder.
	l.want(200, "web", "POST", "/v1/internal/channels/"+far+"/members", api.NewMember{Agent: api.AgentClaude, Nick: "said", Machine: "host", Cwd: l.work}, &ms)
	if got := cwdOf(ms, "said"); got != l.work {
		t.Errorf("a folder said: %q", got)
	}
}
