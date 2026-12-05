package cliusage

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/store"
)

// The transcripts are the real formats' recorded fixtures (internal/transcript/testdata, the same
// as Rhodium's test/fixtures/transcripts), copied into a temp dir; nothing reads the live ones.
const (
	claudeFixture = "../transcript/testdata/question.jsonl"
	codexFixture  = "../transcript/testdata/codex-thread.jsonl"
	piFixture     = "../transcript/testdata/pi-session.jsonl"
)

var day = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

type rig struct {
	t    *testing.T
	st   *store.Store
	dir  string
	who  func(term string, at time.Time) string
	host map[string]bool
	logs []string
	c    *Counter
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "iridium.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &rig{t: t, st: st, dir: t.TempDir(), host: map[string]bool{}}
	r.who = func(string, time.Time) string { return "kumo" }
	r.c = r.counter()
	return r
}

// counter is a counter of the rig's store, as one made at a start.
func (r *rig) counter() *Counter {
	c, err := New(Options{Store: r.st,
		Who:    func(term string, at time.Time) string { return r.who(term, at) },
		Hosted: func(s string) bool { return r.host[s] },
		Logf:   func(f string, a ...any) { r.logs = append(r.logs, fmt.Sprintf(f, a...)) }})
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

// copy puts fixture in the rig's dir as name, and is its path.
func (r *rig) copy(fixture, name string) string {
	b, err := os.ReadFile(fixture)
	if err != nil {
		r.t.Fatal(err)
	}
	p := filepath.Join(r.dir, name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		r.t.Fatal(err)
	}
	return p
}

func (r *rig) append(path, s string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		r.t.Fatal(err)
	}
}

// rows are the usage rows there are, by their time.
func (r *rig) rows() []store.Usage {
	us, err := r.st.UsageSince(0)
	if err != nil {
		r.t.Fatal(err)
	}
	sort.SliceStable(us, func(i, j int) bool { return us[i].At < us[j].At })
	return us
}

func row(u store.Usage) string {
	cost := "-"
	if u.CostUSD != nil {
		cost = fmt.Sprintf("%.9f", *u.CostUSD)
	}
	return fmt.Sprintf("%s %s %s %s %s in=%d out=%d cr=%d cw=%d cost=%s %s %s", time.UnixMilli(u.At).UTC().Format("15:04:05.000"), u.Terminal, u.Session, u.Agent, u.Model, u.Input, u.Output, u.CacheRead, u.CacheWrite, cost, u.Source, u.Term)
}

func want(t *testing.T, got []store.Usage, rows ...string) {
	t.Helper()
	var g []string
	for _, u := range got {
		g = append(g, row(u))
	}
	if strings.Join(g, "\n") != strings.Join(rows, "\n") {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(g, "\n"), strings.Join(rows, "\n"))
	}
}

const claudeID = "00000000-0000-4000-8000-645e563d4553"

// Claude: a turn's usage by model, at its prompt's time, to who pressed Enter before it; a message
// written again as it grows adds only its growth; a line still being written waits; a second
// prompt typed by another is theirs.
func TestClaude(t *testing.T) {
	r := newRig(t)
	p := r.copy(claudeFixture, claudeID+".jsonl")
	link := Link{Session: claudeID, Agent: api.AgentClaude, Path: p, Term: "t-00aa", Started: day}
	r.c.Seen([]Link{link})
	r.c.Pass()
	want(t, r.rows(), "00:00:00.918 kumo "+claudeID+" claude claude-haiku-5-5 in=4 out=135 cr=39195 cw=15978 cost=- cli t-00aa")

	// Its last message again, grown (as Claude writes each part of a message), and a new prompt
	// typed by neon, its reply's line not yet whole.
	r.who = func(_ string, when time.Time) string {
		if when.Before(at("2026-01-01T00:01:00Z")) {
			return "kumo"
		}
		return "neon"
	}
	r.append(p, `{"type":"assistant","timestamp":"2026-01-01T00:00:04.500Z","message":{"id":"msg_000098236921913115594284","model":"claude-haiku-5-5","usage":{"input_tokens":2,"cache_creation_input_tokens":2187,"cache_read_input_tokens":26493,"output_tokens":9}}}`+"\n"+
		`{"type":"user","timestamp":"2026-01-01T00:01:00.100Z","message":{"role":"user","content":"and again"}}`+"\n"+
		`{"type":"assistant","timestamp":"2026-01-01T00:01:02.000Z","message":{"id":"msg_2","model":"claude-opus-5-5","usage":{"input_tokens":3,"cache_creation_input_tokens":10,"cache_read_input_tokens":20,"output_tokens":7}}}`)
	r.c.Pass()
	want(t, r.rows(),
		"00:00:00.918 kumo "+claudeID+" claude claude-haiku-5-5 in=4 out=139 cr=39195 cw=15978 cost=- cli t-00aa")
	r.append(p, "\n")
	r.c.Pass()
	want(t, r.rows(),
		"00:00:00.918 kumo "+claudeID+" claude claude-haiku-5-5 in=4 out=139 cr=39195 cw=15978 cost=- cli t-00aa",
		"00:01:00.100 neon "+claudeID+" claude claude-opus-5-5 in=3 out=7 cr=20 cw=10 cost=- cli t-00aa")
	// Read again, nothing new: nothing more.
	r.c.Pass()
	if n := len(r.rows()); n != 2 {
		t.Fatalf("%d rows", n)
	}
}

// Codex: the growth of its running total, by turn (task_started), its model from turn_context; a
// total said again adds nothing.
func TestCodex(t *testing.T) {
	r := newRig(t)
	p := r.copy(codexFixture, "rollout.jsonl")
	r.c.Seen([]Link{{Session: "codex-1", Agent: api.AgentCodex, Path: p, Term: "t-00bb", Started: day}})
	r.c.Pass()
	want(t, r.rows(),
		"00:00:00.296 kumo codex-1 codex gpt-6-luna in=7080 out=102 cr=37760 cw=0 cost=- cli t-00bb",
		"00:01:00.614 kumo codex-1 codex gpt-5.6-luna in=12538 out=6 cr=6784 cw=0 cost=- cli t-00bb",
		"00:08:04.513 kumo codex-1 codex gpt-5.6-luna in=10999 out=5 cr=6528 cw=0 cost=- cli t-00bb")
}

// pi: each assistant message's usage and the cost it says, to its turn.
func TestPi(t *testing.T) {
	r := newRig(t)
	p := r.copy(piFixture, "pi.jsonl")
	r.c.Seen([]Link{{Session: "pi-1", Agent: api.AgentPi, Path: p, Term: "t-00cc", Started: day}})
	r.c.Pass()
	got := r.rows()
	if len(got) != 1 {
		t.Fatalf("rows: %v", got)
	}
	u := got[0]
	if u.Model != "deepseek/deepseek-flash" || u.Input != 1361 || u.Output != 59 || u.CacheRead != 2176 || u.CostUSD == nil || math.Abs(*u.CostUSD-(0.000437472+5.4684e-05)) > 1e-12 || u.At != at("2026-01-01T00:00:00.447Z").UnixMilli() {
		t.Fatalf("pi: %s", row(u))
	}
}

// Never one of Iridium's own sessions: its driver counts it.
func TestHostedLeft(t *testing.T) {
	r := newRig(t)
	p := r.copy(claudeFixture, claudeID+".jsonl")
	r.host[claudeID] = true
	r.c.Seen([]Link{{Session: claudeID, Agent: api.AgentClaude, Path: p, Term: "t-00aa", Started: day}})
	r.c.Pass()
	r.c.Pass()
	if n := len(r.rows()); n != 0 {
		t.Fatalf("%d rows", n)
	}
	if cs, _ := r.st.CLICursors(0); len(cs) != 0 {
		t.Fatalf("cursors: %+v", cs)
	}
	if len(r.logs) != 1 {
		t.Fatalf("logged: %q", r.logs)
	}
}

// A session resumed in a terminal: what its transcript has from before the process is not counted.
func TestOnlySinceItStarted(t *testing.T) {
	r := newRig(t)
	p := r.copy(claudeFixture, claudeID+".jsonl")
	r.c.Seen([]Link{{Session: claudeID, Agent: api.AgentClaude, Path: p, Term: "t-00aa", Started: at("2026-01-01T00:00:05Z")}})
	r.c.Pass()
	// Its first message (00:00:02.8) is before, the second (00:00:04.1) within the start's slack.
	want(t, r.rows(), "00:00:04.080 kumo "+claudeID+" claude claude-haiku-5-5 in=2 out=5 cr=26493 cw=2187 cost=- cli t-00aa")
}

// Iridium started again: a transcript read recently is read on from where it was left, its turns
// counted to whom its last were (the terminal gone); its process gone, it is read once more to its
// end and left.
func TestAfterRestart(t *testing.T) {
	r := newRig(t)
	p := r.copy(claudeFixture, claudeID+".jsonl")
	r.c.Seen([]Link{{Session: claudeID, Agent: api.AgentClaude, Path: p, Term: "t-00aa", Started: day}})
	r.c.Pass()
	r.append(p, `{"type":"user","timestamp":"2026-01-01T00:02:00Z","message":{"role":"user","content":"more"}}`+"\n"+
		`{"type":"assistant","timestamp":"2026-01-01T00:02:01Z","message":{"id":"msg_3","model":"claude-haiku-5-5","usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":2}}}`+"\n")
	r.who = func(string, time.Time) string { return "" } // the terminal is gone with the old Iridium
	r.c = r.counter()
	r.c.Pass()
	got := r.rows()
	if len(got) != 2 || row(got[1]) != "00:02:00.000 kumo "+claudeID+" claude claude-haiku-5-5 in=1 out=2 cr=0 cw=0 cost=- cli t-00aa" {
		t.Fatalf("rows: %v", got)
	}
	// Once read to its end, not again without its process.
	r.append(p, `{"type":"assistant","timestamp":"2026-01-01T00:02:03Z","message":{"id":"msg_4","model":"claude-haiku-5-5","usage":{"input_tokens":1,"output_tokens":1}}}`+"\n")
	r.c.Pass()
	if n := len(r.rows()); n != 2 {
		t.Fatalf("%d rows", n)
	}
	// Its process ends: its last lines read once more.
	r.c.Seen([]Link{{Session: claudeID, Agent: api.AgentClaude, Path: p, Term: "t-00aa", Started: day}})
	r.c.Pass()
	r.c.Seen(nil)
	r.append(p, `{"type":"assistant","timestamp":"2026-01-01T00:02:04Z","message":{"id":"msg_5","model":"claude-haiku-5-5","usage":{"input_tokens":0,"output_tokens":4}}}`+"\n")
	r.c.Pass()
	got = r.rows()
	if len(got) != 2 || got[1].Output != 2+1+4 {
		t.Fatalf("rows: %v", got)
	}
}

// Another file under its path (rewritten): read again from its start, lines from before the run
// left out.
func TestAnotherFile(t *testing.T) {
	r := newRig(t)
	p := r.copy(claudeFixture, claudeID+".jsonl")
	link := Link{Session: claudeID, Agent: api.AgentClaude, Path: p, Term: "t-00aa", Started: at("2026-01-01T00:00:30Z")}
	r.c.Seen([]Link{link})
	r.c.Pass()
	if n := len(r.rows()); n != 0 {
		t.Fatalf("%d rows before it started", n)
	}
	b, _ := os.ReadFile(p)
	b = append([]byte(`{"type":"user","timestamp":"2026-01-01T00:01:00Z","message":{"role":"user","content":"x"}}`+"\n"+
		`{"type":"assistant","timestamp":"2026-01-01T00:01:01Z","message":{"id":"m","model":"claude-haiku-5-5","usage":{"input_tokens":5,"output_tokens":6}}}`+"\n"), b...)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r.c.Pass()
	want(t, r.rows(), "00:01:00.000 kumo "+claudeID+" claude claude-haiku-5-5 in=5 out=6 cr=0 cw=0 cost=- cli t-00aa")
	if len(r.logs) == 0 {
		t.Fatal("not logged")
	}
}
