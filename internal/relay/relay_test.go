package relay

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/deliver"
	"github.com/kumoSleeping/iridium/internal/session"
)

// The count of agents passing a message on is a channel's, begun anew by a person speaking in
// it: nothing of one channel's run counts in another, nor outlives its run.
func TestChainsByChannel(t *testing.T) {
	var c Chains
	lk := c.Person("ch1", "me")
	c.pass("ch1", "a", Link{Epoch: lk.Epoch, Hop: 3})
	if got := c.Of("ch1", "a"); got.Hop != 3 || got.Origin != "me" {
		t.Errorf("as passed: %+v", got)
	}
	c.pass("ch1", "a", Link{Epoch: lk.Epoch, Hop: 1})
	if got := c.Of("ch1", "a"); got.Hop != 3 {
		t.Errorf("a shorter line shortened the count: %+v", got)
	}
	if got := c.Of("ch2", "a"); got.Hop != 0 {
		t.Errorf("one channel's count in another: %+v", got)
	}
	next := c.Person("ch1", "you")
	if got := c.Of("ch1", "a"); got.Hop != 0 || got.Origin != "you" || got.Epoch != next.Epoch {
		t.Errorf("after a person spoke: %+v", got)
	}
	// Turns of words alone count as idle, one with a tool called begins that anew.
	from := deliver.From{Session: "a"}
	if got := c.Reach(from, Link{Hop: 2, Idle: 2}); got.Hop != 3 || got.Idle != 3 {
		t.Errorf("words alone: %+v", got)
	}
	c.saw(session.Notice{Kind: session.NoticeTool, Session: "a"})
	if got := c.Reach(from, Link{Hop: 2, Idle: 2}); got.Hop != 3 || got.Idle != 0 {
		t.Errorf("a tool called: %+v", got)
	}
	c.saw(session.Notice{Kind: session.NoticeTurnStart, Session: "a"})
	if got := c.Reach(from, Link{Hop: 2, Idle: 2}); got.Idle != 3 {
		t.Errorf("a new turn, no tool yet: %+v", got)
	}
	// What was on its way as the person spoke belongs to the run that is over.
	c.pass("ch1", "a", Link{Epoch: lk.Epoch, Hop: 4})
	if got := c.Of("ch1", "a"); got.Hop != 0 {
		t.Errorf("a pass of the run before counted: %+v", got)
	}
}

// What an agent is given of earlier messages names their files, no paths (kumo, 2026-11-16).
func TestFileNames(t *testing.T) {
	t.Parallel()
	got := fileNames("look at these\n\n[附件] `/home/u/a.png`\n[文件] `/w/report.pdf`", []api.FileRef{{Name: "a.png", Path: "/home/u/a.png"}, {Name: "c.txt", Path: "/x/c.txt"}})
	if want := "look at these\n（附件：a.png、report.pdf、c.txt）"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := fileNames("plain words", nil); got != "plain words" {
		t.Errorf("no files: %q", got)
	}
}

// A turn ended in an error is said short: the usual ones by name, else its first line.
func TestErrorWords(t *testing.T) {
	for in, want := range map[string]string{
		"API Error: 402 Insufficient Balance (request_id: x)": "余额不足",
		"401 Unauthorized":                  "认证失败",
		"Error: rate limit exceeded, retry": "请求太频繁",
		"the process crashed\nstack trace":  "the process crashed",
		"":                                  "",
	} {
		if got := errorWords(in); got != want {
			t.Errorf("errorWords(%q) = %q, want %q", in, got, want)
		}
	}
}

// What is added for an agent as its last one is done is done once, by one goroutine: run let go
// of an emptied queue before it left, an add then started a second run, both did the same one and
// the second sliced an empty queue (a panic on CI).
func TestAnswersOneRun(t *testing.T) {
	var a answers
	var done atomic.Int64
	const n = 2000
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.add("s"+string(rune('a'+i%3)), func() { done.Add(1) })
		}()
	}
	wg.Wait()
	a.wg.Wait()
	if got := done.Load(); got != n {
		t.Fatalf("done %d times, want %d", got, n)
	}
}
