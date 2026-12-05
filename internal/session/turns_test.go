package session

import "testing"

// Turns stamps each notice with its turn: an input taken between turns is the next turn's, which
// its start then has; words with no turn begun open one of their own; the end closes it; a notice
// with a turn keeps it.
func TestTurnsStamp(t *testing.T) {
	var ts Turns
	stamp := func(kind NoticeKind) string {
		n := Notice{Session: "s", Kind: kind}
		ts.Stamp(&n)
		return n.Turn
	}
	taken := stamp(NoticeTaken)
	start := stamp(NoticeTurnStart)
	if taken == "" || start != taken {
		t.Fatalf("taken %q, the start %q", taken, start)
	}
	if got := stamp(NoticeTaken); got != start {
		t.Fatalf("taken in the turn: %q", got)
	}
	if got := stamp(NoticeTool); got != start {
		t.Fatalf("a tool: %q", got)
	}
	if got := stamp(NoticeTurnEnd); got != start {
		t.Fatalf("the end: %q", got)
	}
	// After its end: no turn; words alone begin one (a turn going on across a restart).
	if got := stamp(NoticeStatus); got != "" {
		t.Fatalf("at rest: %q", got)
	}
	words := stamp(NoticeMessage)
	if words == "" || words == start {
		t.Fatalf("words with no turn begun: %q", words)
	}
	if got := stamp(NoticeEnded); got != words {
		t.Fatalf("the process's end: %q", got)
	}
	// The next start is a new one, and another session's are its own.
	if got := stamp(NoticeTurnStart); got == "" || got == start || got == words {
		t.Fatalf("the next start: %q", got)
	}
	o := Notice{Session: "o", Kind: NoticeTool}
	ts.Stamp(&o)
	if o.Turn == "" || o.Turn == stamp(NoticeTool) {
		t.Fatalf("another session's: %q", o.Turn)
	}
	kept := Notice{Session: "s", Kind: NoticeTool, Turn: "given"}
	ts.Stamp(&kept)
	if kept.Turn != "given" {
		t.Fatalf("a turn given: %q", kept.Turn)
	}
}
