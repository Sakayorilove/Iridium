package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/route"
)

// A call held for its tasks is waited out for three seconds in tests, not half a minute: long
// enough that a machine busy with every test at once does not let one go before its turn began.
func init() { heldGrace = 3 * time.Second }

// held are session id's calls held for background tasks.
func (l *live) held(id string) []route.Call {
	var out []route.Call
	for _, c := range l.s.route.Open(id) {
		if c.Held {
			out = append(out, c)
		}
	}
	return out
}

// waitHeld waits until session id has n calls open, all held for its background tasks, and gives
// the first task they wait for.
func (l *live) waitHeld(id string, n int) string {
	l.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		all := len(l.s.route.Open(id))
		if h := l.held(id); len(h) == n && all == n {
			var st api.SessionState
			if l.do("web", "GET", "/v1/internal/sessions/"+id, nil, &st); st.Status == api.StatusIdle {
				if n == 0 || len(h[0].Tasks) == 0 {
					return ""
				}
				return h[0].Tasks[0]
			}
		}
		if time.Now().After(deadline) {
			l.t.Fatalf("%s: %d calls open, held %+v; want %d held", id, all, l.held(id), n)
		}
	}
}

// count is how many messages of channel id have part.
func (l *live) count(id, part string) (n int) {
	for _, m := range l.said("web", id) {
		if strings.Contains(m, part) {
			n++
		}
	}
	return n
}

func (l *live) stopTask(id, task string) {
	l.t.Helper()
	l.want(200, "web", "POST", "/v1/internal/sessions/"+id+"/tasks/"+task+"/stop", nil, nil)
}

// An agent called in a channel sends a task to the background and ends its turn; as the task
// ends it begins a turn itself, with no message of ours, and what it writes then is said in the
// channel too (kumo, 2026-11-26: the report stayed in the agent's own session, the call closed
// as the first turn ended). No line that it said nothing meanwhile; the call closed after.
func TestBackgroundReportSaidWhereCalled(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	code, r := l.send("web", ch, api.Send{Text: "@claude2 build it BGREPORT"})
	if code != 200 {
		t.Fatalf("send: %d", code)
	}
	l.waitSaid("web", ch, fmt.Sprintf("ok: #%d: @claude2 build it BGREPORT", r.Seq))
	l.waitSaid("web", ch, "report: brep1")
	l.noCalls(second)
	l.idle(second)
	time.Sleep(300 * time.Millisecond)
	if n := l.count(ch, "report: brep1"); n != 1 {
		t.Errorf("the report said %d times:\n%s", n, strings.Join(l.said("web", ch), "\n"))
	}
	if n := l.count(ch, "无回复（#"); n != 0 {
		t.Errorf("told it said nothing:\n%s", strings.Join(l.said("web", ch), "\n"))
	}
}

// With no words in the turn that started the task, nothing is told of its silence while the
// task runs: the report is its answer.
func TestBackgroundSilentFirstTurn(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	if code, _ := l.send("web", ch, api.Send{Text: "@claude2 (say nothing) BGSTAY"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	task := l.waitHeld(second, 1)
	time.Sleep(heldGrace + 500*time.Millisecond)
	if n := l.count(ch, "无回复（#"); n != 0 {
		t.Fatalf("told it said nothing while its task ran:\n%s", strings.Join(l.said("web", ch), "\n"))
	}
	if len(l.held(second)) != 1 {
		t.Fatal("the held call was closed while its task ran")
	}
	l.stopTask(second, task)
	l.waitSaid("web", ch, "report: "+task)
	l.noCalls(second)
	if n := l.count(ch, "无回复（#"); n != 0 {
		t.Errorf("told it said nothing:\n%s", strings.Join(l.said("web", ch), "\n"))
	}
}

// While the task runs: another call of the same channel is answered and closed, the held one
// kept; what the agent does for another channel (the one made for it by speaking to its session)
// stays there; then the report is said where the task was asked for.
func TestBackgroundOtherTurnsMeanwhile(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	if code, _ := l.send("web", ch, api.Send{Text: "@claude2 build it BGSTAY"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	task := l.waitHeld(second, 1)

	code, r := l.send("web", ch, api.Send{Text: "@claude2 and this"})
	if code != 200 {
		t.Fatalf("send: %d", code)
	}
	l.waitSaid("web", ch, fmt.Sprintf("ok: #%d: @claude2 and this", r.Seq))
	if got := l.waitHeld(second, 1); got != task {
		t.Fatalf("held for %q, want %q", got, task)
	}

	// Spoken to at its session: said in the channel made for it, and answered there.
	code, own := l.send("web", second, api.Send{Text: "its own work"})
	if code != 200 || own.Session == "" || own.Session == ch || own.Session == second {
		t.Fatalf("send to the second: %d %+v", code, own)
	}
	l.waitReply("web", own.Session, "ok: its own work")
	l.waitHeld(second, 1)
	time.Sleep(300 * time.Millisecond)
	if n := l.count(ch, "its own work"); n != 0 {
		t.Fatalf("its turn for another channel said in this one:\n%s", strings.Join(l.said("web", ch), "\n"))
	}

	l.stopTask(second, task)
	l.waitSaid("web", ch, "report: "+task)
	l.noCalls(second)
	if n := l.count(ch, "无回复（#"); n != 0 {
		t.Errorf("told it said nothing:\n%s", strings.Join(l.said("web", ch), "\n"))
	}
}

// An agent in two channels, a task running for each: each report is said in the channel its
// task was asked for in, not in the other.
func TestBackgroundReportsAcrossChannels(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	other := l.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: l.work, Text: "another"})
	l.waitReply("web", other, "ok: another")
	l.want(200, "web", "POST", "/v1/internal/channels/"+other+"/members", api.NewMember{Session: second}, nil)
	nick := l.s.ch.Nick(second)

	if code, _ := l.send("web", ch, api.Send{Text: "@" + nick + " one BGSTAY"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	first := l.waitHeld(second, 1)
	if code, _ := l.send("web", other, api.Send{Text: "@" + nick + " two BGSTAY"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	l.waitHeld(second, 2)
	var later string
	for _, c := range l.held(second) {
		if c.Channel == other {
			if len(c.Tasks) != 1 || c.Tasks[0] == first {
				t.Fatalf("the other channel's call waits for %v (the first: %s)", c.Tasks, first)
			}
			later = c.Tasks[0]
		} else if !slices.Equal(c.Tasks, []string{first}) {
			t.Fatalf("the first channel's call waits for %v, want %s", c.Tasks, first)
		}
	}

	// The earlier one ends first: its report goes to the earlier channel, though the other
	// call is the later.
	l.stopTask(second, first)
	l.waitSaid("web", ch, "report: "+first)
	l.waitHeld(second, 1)
	l.stopTask(second, later)
	l.waitSaid("web", other, "report: "+later)
	l.noCalls(second)
	time.Sleep(300 * time.Millisecond)
	if l.count(other, "report: "+first) != 0 || l.count(ch, "report: "+later) != 0 {
		t.Errorf("a report said in the wrong channel:\n%s\n--\n%s", strings.Join(l.said("web", ch), "\n"), strings.Join(l.said("web", other), "\n"))
	}
	for _, c := range []string{ch, other} {
		if n := l.count(c, "无回复（#"); n != 0 {
			t.Errorf("told it said nothing:\n%s", strings.Join(l.said("web", c), "\n"))
		}
	}
}

// A task stopped, with no turn of the agent's after: the held call is closed once it was waited
// out, and not before. It had spoken: no line.
func TestBackgroundTaskStoppedNoReport(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	if code, _ := l.send("web", ch, api.Send{Text: "@claude2 build it BGQUIET"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	task := l.waitHeld(second, 1)
	l.stopTask(second, task)
	time.Sleep(heldGrace / 2)
	if len(l.held(second)) != 1 {
		t.Fatal("closed before it was waited out")
	}
	l.noCalls(second)
	if n := l.count(ch, "无回复（#"); n != 0 {
		t.Errorf("told it said nothing:\n%s", strings.Join(l.said("web", ch), "\n"))
	}
}

// The agent's process stopped with a task running: the task went with it, the held call is
// closed.
func TestBackgroundProcessStopped(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	if code, _ := l.send("web", ch, api.Send{Text: "@claude2 build it BGQUIET"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	l.waitHeld(second, 1)
	l.want(200, "web", "POST", "/v1/internal/sessions/"+second+"/stop", nil, nil)
	l.noCalls(second)
}

// No call open and a turn the agent began itself: what it writes is said in the channel it was
// started for, the only one it is in.
func TestOwnTurnSaidInItsChannel(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	if code, _ := l.send("web", ch, api.Send{Text: "@claude2 build it BGSTAY"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	task := l.waitHeld(second, 1)
	l.s.route.Close(second, func(route.Call) bool { return true })
	l.stopTask(second, task)
	l.waitSaid("web", ch, "report: "+task)
	l.idle(second)
	time.Sleep(300 * time.Millisecond)
	if n := l.count(ch, "report: "+task); n != 1 {
		t.Errorf("said %d times:\n%s", n, strings.Join(l.said("web", ch), "\n"))
	}
}

// A call held as the daemon stopped. Its task over by the time the next one looks, the agent at
// rest: what it wrote meanwhile is said where it was called and the call closed, as any turn
// that ended while nobody listened. Its task running still: it stays held.
func TestHeldCallAcrossRestart(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	// What it wrote, said nowhere in the channel: a turn in the channel made for it by speaking to
	// its session.
	code, own := l.send("web", second, api.Send{Text: "the report"})
	if code != 200 || own.Session == "" || own.Session == ch || own.Session == second {
		t.Fatalf("send: %d %+v", code, own)
	}
	l.waitReply("web", own.Session, "ok: the report")
	l.idle(second)
	// That turn's end done with, as it was before the daemon stopped.
	l.settled(second)
	l.s.route.Add(route.Call{Session: second, Channel: ch, Seq: 1, Spoke: true, Held: true, Tasks: []string{"gone"}})
	if n := l.count(ch, "the report"); n != 0 {
		t.Fatalf("said in the channel before it was looked for:\n%s", strings.Join(l.said("web", ch), "\n"))
	}
	l.s.settleMissed()
	// Its answer begins with the number its words had where they were said ("ok: #1 …").
	l.waitSaid("web", ch, "ok: #", "the report")
	l.noCalls(second)

	if code, _ := l.send("web", ch, api.Send{Text: "@claude2 build it BGSTAY"}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	task := l.waitHeld(second, 1)
	l.s.settleMissed()
	time.Sleep(300 * time.Millisecond)
	if got := l.waitHeld(second, 1); got != task {
		t.Fatalf("held for %q, want %q", got, task)
	}
	l.stopTask(second, task)
	l.waitSaid("web", ch, "report: "+task)
	l.noCalls(second)
}
