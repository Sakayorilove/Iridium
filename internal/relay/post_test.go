package relay

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// A person's words wake the agent they name, and only it: said in the channel, given to it under
// their number with the channel's call (session.Call), the call kept; the one not named is not
// given it.
func TestPostWakesNamed(t *testing.T) {
	g := newRig(t)
	g.channel("c1", 1, "a", "b")
	out, err := g.r.Post(context.Background(), person("c1", "@a look"))
	if err != nil || out.Seq != 2 || !out.Said {
		t.Fatalf("post: %+v %v", out, err)
	}
	got := g.ss.given("a")
	if len(got) != 1 || got[0].call.Channel != "c1" || got[0].call.Seq != 2 || !strings.HasPrefix(got[0].text, "#2: ") || !strings.Contains(got[0].text, "@a look") {
		t.Fatalf("given to a: %+v", got)
	}
	if len(g.ss.given("b")) != 0 {
		t.Errorf("given to b too: %+v", g.ss.given("b"))
	}
	if c, ok := g.rt.Working("a"); ok || c.Channel != "" {
		// Not taken yet by a turn: no turn works on it.
		t.Errorf("working before a turn took it: %+v", c)
	}
	if calls, _ := g.st.OpenCalls(); len(calls) != 1 || calls[0].Session != "a" || calls[0].Channel != "c1" || calls[0].Seq != 2 {
		t.Errorf("the call kept: %+v", calls)
	}
	if m, _ := g.log.Get("c1", 2); m.Kind != channel.KindUser || m.Author != "u1" {
		t.Errorf("said as: %+v", m)
	}
	g.wait("the scripts told", func() bool {
		g.h.mu.Lock()
		defer g.h.mu.Unlock()
		return len(g.h.heard) == 1 && g.h.heard[0] == "c1 2 ir_web/u1"
	})
}

// A message no agent could take is taken back: not said, and the refusal is the sender's.
func TestPostUndelivered(t *testing.T) {
	g := newRig(t)
	g.channel("c1", 0, "a")
	g.ss.fail["a"] = errors.New("gone")
	if _, err := g.r.Post(context.Background(), person("c1", "@a hi")); err == nil {
		t.Fatal("no error")
	}
	if ms, _ := g.log.List("c1", 0, -1, 10); len(ms) != 0 {
		t.Errorf("still said: %+v", ms)
	}
	if calls, _ := g.st.OpenCalls(); len(calls) != 0 {
		t.Errorf("a call kept for what was not given: %+v", calls)
	}
}

// An agent speaking with ir is held to what it has seen: with too much unseen it is refused and
// given what it missed; its place moves past it.
func TestPostBehind(t *testing.T) {
	g := newRig(t)
	g.channel("c1", BehindMax+1, "a")
	p := person("c1", "hello")
	p.Session = "a"
	_, err := g.r.Post(context.Background(), p)
	var be *BehindError
	if !errors.As(err, &be) || !strings.Contains(be.Text, "m0") {
		t.Fatalf("not refused: %v", err)
	}
	if _, by := g.r.Agents("c1"); by["a"].Seen != int64(BehindMax+1) {
		t.Errorf("its place: %d", by["a"].Seen)
	}
	out, err := g.r.Post(context.Background(), p)
	if err != nil || out.Seq != int64(BehindMax+2) {
		t.Fatalf("after reading: %+v %v", out, err)
	}
	if m, _ := g.log.Get("c1", out.Seq); m.Kind != channel.KindSaid || m.Author != store.AgentMember("a") || !m.D.Sent {
		t.Errorf("said as: %+v", m)
	}
}

// An agent's last words in its turn are given to the agent they name (passOn), under the
// sender's nick; past MaxHops in a row nobody is, and the channel says it is paused.
func TestSaidPassesOn(t *testing.T) {
	g := newRig(t)
	g.channel("c1", 1, "a", "b")
	g.called("a", "t1", "c1", 1)
	g.notice("a", "t1", session.Notice{Kind: session.NoticeTurnStart})
	g.notice("a", "t1", session.Notice{Kind: session.NoticeMessage, Text: "@b your turn"})
	g.notice("a", "t1", session.Notice{Kind: session.NoticeTurnEnd})
	g.wait("b given a's words", func() bool { return len(g.ss.given("b")) == 1 })
	got := g.ss.given("b")[0]
	if got.call.Channel != "c1" || !strings.Contains(got.text, "@b your turn") || got.call.From != session.From("local", "@a") {
		t.Fatalf("given to b: %+v", got)
	}
	// The run counts it: what b passes on now stands one further.
	if lk := g.r.Chain.Of("c1", "b"); lk.Hop != 1 {
		t.Errorf("b's place in the run: %+v", lk)
	}
}

// A call a person stopped is told as stopped, by whom, not as said nothing.
func TestStoppedCall(t *testing.T) {
	g := newRig(t)
	g.channel("c1", 1, "a")
	g.called("a", "t1", "c1", 1)
	g.notice("a", "t1", session.Notice{Kind: session.NoticeTurnStart})
	g.r.MarkStopped("a", "kumo")
	g.notice("a", "t1", session.Notice{Kind: session.NoticeEnded})
	g.wait("the line", func() bool {
		ms, _ := g.log.List("c1", 0, -1, 10)
		for _, m := range ms {
			if m.Kind == channel.KindNote && m.Text == fmt.Sprintf("@a 已被 kumo 停止（#%d）", 1) {
				return true
			}
		}
		return false
	})
	g.wait("its call closed", func() bool { calls, _ := g.st.OpenCalls(); return len(calls) == 0 })
}

// A command is one agent's (docs/channels.md "叫起谁"): "@nick /command" by a person, the mention
// of exactly one agent, the command after it; "/command" alone in a channel of one agent. Words
// before it, several named, a nick of no agent there, no command of the agent's: none.
func TestCommand(t *testing.T) {
	g := newRig(t)
	g.channel("c1", 0, "a", "b")
	g.channel("c2", 0, "a")
	for _, c := range []struct {
		ch, text string
		person   bool
		to, cmd  string
	}{
		{"c1", "@b /compact", true, "b", "/compact"},
		{"c1", "  @B\n/compact now ", true, "b", "/compact now"},
		{"c1", `<at id="agent:a"/> /compact`, true, "a", "/compact"},
		{"c1", "@a /clear", true, "a", "/clear"},
		{"c1", "@b /compact", false, "", ""},
		{"c1", "@a @b /compact", true, "", ""},
		{"c1", "look @b /compact", true, "", ""},
		{"c1", "@z /compact", true, "", ""},
		{"c1", "@b /home/x", true, "", ""},
		{"c1", "@b/compact", true, "", ""},
		{"c1", "/compact", true, "", ""},
		{"c2", "/compact", false, "a", "/compact"},
		{"c2", "@a /compact", true, "a", "/compact"},
	} {
		to, cmd, ok := g.r.Command(c.ch, c.text, c.person)
		if ok != (c.to != "") || ok && (to != c.to || cmd != c.cmd) {
			t.Errorf("%s %q (person %v): %q %q %v, want %q %q", c.ch, c.text, c.person, to, cmd, ok, c.to, c.cmd)
		}
	}
}
