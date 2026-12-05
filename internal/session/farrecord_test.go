package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/transcript"
)

func claudeLines(t *testing.T, ls ...map[string]any) string {
	t.Helper()
	var b strings.Builder
	for _, l := range ls {
		j, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(j)
		b.WriteByte('\n')
	}
	return b.String()
}

func cUser(uuid, s string) map[string]any {
	return map[string]any{"type": "user", "uuid": uuid, "timestamp": "2026-01-01T00:00:00.000Z", "message": map[string]any{"role": "user", "content": s}}
}

func cSaid(s string) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": "2026-01-01T00:00:01.000Z", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": s}}}}
}

// A session another Iridium runs reads its record from the cache RecordLines fill: in the
// agent's own format, each piece once however often it comes (a replay, a reconnect), all again
// on a reset.
func TestRecordCache(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	id, err := r.m.Create(bg, api.NewSession{Cwd: r.cwd}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.meta.Agent = agents.Link
	h.file = nil
	h.mu.Unlock()
	if at, head := r.m.FarHave(id); at != 0 || head != "" {
		t.Fatalf("an empty cache has %d %q", at, head)
	}
	if p, err := r.m.Messages(id, -1, -1); err != nil || len(p.Blocks) != 0 {
		t.Fatalf("nothing yet: %+v %v", p.Blocks, err)
	}
	one := claudeLines(t, cUser("u1", "hello"), cSaid("hi there"))
	two := claudeLines(t, cSaid("and more"))
	h.onEvent(agent.RecordLines{At: 0, Len: int64(len(one)), Head: "h1", Data: one, Reset: true, Kind: api.AgentClaude})
	h.onEvent(agent.RecordLines{At: 0, Len: int64(len(one)), Head: "h1", Data: one, Kind: api.AgentClaude}) // again: had
	h.onEvent(agent.RecordLines{At: 999, Len: 5, Head: "h1", Data: "nope\n", Kind: api.AgentClaude})        // not where it ends
	h.onEvent(agent.RecordLines{At: int64(len(one)), Len: int64(len(two)) + 7, Head: "h1", Data: two, Kind: api.AgentClaude})
	texts := func() []string {
		t.Helper()
		p, err := r.m.Messages(id, -1, -1)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, b := range p.Blocks {
			out = append(out, string(b.Kind)+":"+b.Text)
		}
		return out
	}
	if got := strings.Join(texts(), "|"); got != "user:hello|assistant:hi there|assistant:and more" {
		t.Fatalf("read as Claude's: %s", got)
	}
	// Where it goes is where in that record (the lines there 7 bytes longer, masked here).
	if at, head := r.m.FarHave(id); at != int64(len(one)+len(two)+7) || head != "h1" {
		t.Fatalf("has %d %q", at, head)
	}
	// Another record there: all again.
	again := claudeLines(t, cUser("u9", "fresh"))
	h.onEvent(agent.RecordLines{At: 0, Len: int64(len(again)), Head: "h2", Data: again, Reset: true, Kind: api.AgentClaude})
	if got := strings.Join(texts(), "|"); got != "user:fresh" {
		t.Fatalf("after a reset: %s", got)
	}
	// Its own record of what it was told is not written: the cache is all.
	h.onEvent(agent.Record{Entry: transcript.Entry{Kind: "user", Text: "x", ID: "i1"}, Sent: true})
	if _, err := os.Stat(filepath.Join(h.dir, "record.jsonl")); err == nil {
		t.Fatal("a record of its own written")
	}
}

// What a record has from a place: whole lines only, a long line whole, its head as far as that.
func TestRecordFrom(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "r.jsonl")
	long := strings.Repeat("x", 3000)
	os.WriteFile(path, []byte("one\n"+long+"\nthree"), 0o600)
	f, _ := os.Open(path)
	defer f.Close()
	fi, _ := f.Stat()
	b, err := wholeLines(f, 0, fi.Size(), 2)
	if err != nil || string(b) != "one\n" {
		t.Fatalf("first: %q %v", b, err)
	}
	b, _ = wholeLines(f, 4, fi.Size(), 100)
	if string(b) != long+"\n" {
		t.Fatalf("a long line: %d bytes", len(b))
	}
	if b, _ := wholeLines(f, int64(4+len(long)+1), fi.Size(), 100); len(b) != 0 {
		t.Fatalf("a line not whole: %q", b)
	}
}

// A session that ran at another computer, relinked: of kind Link, here, its mirrored record the
// start of its cache, carried on from its end.
func TestRelink(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	id, err := r.m.Create(bg, api.NewSession{Cwd: r.cwd}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.Stop(bg, id); err != nil {
		t.Fatal(err)
	}
	r.waitState(id, "stopped", func(s *api.SessionState) bool { return !s.Live })
	h, _ := r.m.get(id)
	mirror := filepath.Join(h.dir, "remote", "t.jsonl")
	os.MkdirAll(filepath.Dir(mirror), 0o700)
	lines := claudeLines(t, cUser("u1", "from before"), cSaid("as I was"))
	os.WriteFile(mirror, []byte(lines), 0o600)
	b, _ := json.Marshal(remoteTranscript{Path: "/there/t.jsonl", Local: mirror})
	os.WriteFile(filepath.Join(h.dir, fileRemoteTranscript), b, 0o600)
	h.mu.Lock()
	h.meta.Machine = "pc1"
	h.mu.Unlock()
	if ran := r.m.RanElsewhere(); len(ran) != 1 || ran[0].ID != id || ran[0].Machine != "pc1" {
		t.Fatalf("ran elsewhere: %+v", ran)
	}
	if err := r.m.Relink(id); err != nil {
		t.Fatal(err)
	}
	if len(r.m.RanElsewhere()) != 0 {
		t.Fatal("still ran elsewhere")
	}
	if m, ok := r.m.MachineOf(id); !ok || m != "" {
		t.Fatalf("machine %q", m)
	}
	// Shown as it was: its marker is kept by kind, and without one it would be archived.
	if st, err := r.m.State(id); err != nil || st.Archived {
		t.Fatalf("archived once relinked: %v", err)
	}
	at, head := r.m.FarHave(id)
	if at != int64(len(lines)) || head == "" {
		t.Fatalf("has %d %q", at, head)
	}
	more := claudeLines(t, cSaid("and now"))
	h.onEvent(agent.RecordLines{At: at, Len: int64(len(more)), Head: head, Data: more, Kind: api.AgentClaude})
	p, err := r.m.Messages(id, -1, -1)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range p.Blocks {
		got = append(got, b.Text)
	}
	if strings.Join(got, "|") != "from before|as I was|and now" {
		t.Fatalf("record: %q", got)
	}
	if err := r.m.Relink(id); err == nil {
		t.Fatal("relinked twice")
	}
}
