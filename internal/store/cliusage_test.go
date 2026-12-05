package store

import (
	"testing"
	"time"
)

// A CLI's turn read in pieces is one row; its rows are summed apart from those through Iridium of
// the same day, login and model; the cursor goes with them.
func TestCLIUsage(t *testing.T) {
	s, _ := open(t)
	at := time.Now().UnixMilli()
	cost := 0.5
	if err := s.AddUsage(Usage{At: at, Terminal: "kumo", Session: "hosted", Agent: "claude", Model: "claude-opus-5-5", Input: 10, CostUSD: &cost}); err != nil {
		t.Fatal(err)
	}
	cur := CLICursor{Path: "/t/a.jsonl", Session: "cli-1", Agent: "claude", Term: "t-00aa", Who: "kumo", Since: at - 1000, Offset: 100, Head: "h", Last: "{}"}
	piece := Usage{At: at, Terminal: "kumo", Session: "cli-1", Agent: "claude", Model: "claude-opus-5-5", Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4, Source: SourceCLI, Term: "t-00aa"}
	if err := s.SetCLICursor(cur, piece); err != nil {
		t.Fatal(err)
	}
	// The same turn read on, counted to whom it was first.
	piece.Terminal, piece.Output = "neon", 5
	cur.Offset = 200
	if err := s.SetCLICursor(cur, piece); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCLICursor(cur, Usage{Session: "x"}); err == nil {
		t.Fatal("a row not of source cli taken")
	}
	days, err := s.UsageByDay(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 {
		t.Fatalf("days: %+v", days)
	}
	for _, d := range days {
		switch d.Source {
		case "":
			if d.Input != 10 || d.CostUSD != 0.5 || d.Turns != 1 {
				t.Errorf("through Iridium: %+v", d)
			}
		case SourceCLI:
			if d.Terminal != "kumo" || d.Input != 2 || d.Output != 7 || d.CacheRead != 6 || d.CacheWrite != 8 || d.Turns != 1 || d.CostUSD != 0 {
				t.Errorf("cli: %+v", d)
			}
		default:
			t.Errorf("source %q", d.Source)
		}
	}
	cs, err := s.CLICursors(0)
	if err != nil || len(cs) != 1 || cs[0].Offset != 200 || cs[0].At == 0 {
		t.Fatalf("cursors: %+v %v", cs, err)
	}
	if err := s.DropCLICursors(time.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if cs, _ := s.CLICursors(0); len(cs) != 0 {
		t.Fatalf("kept: %+v", cs)
	}
}
