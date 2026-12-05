package server

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
)

// fakeRecord is a record that grows, and the taps on it.
type fakeRecord struct {
	mu   sync.Mutex
	data string
	tap  func(agent.Event)
	grew func()
}

func (r *fakeRecord) head(n int64) string {
	sum := sha256.Sum256([]byte(r.data[:min(n, 4096, int64(len(r.data)))]))
	return hex.EncodeToString(sum[:])
}

func (r *fakeRecord) RecordFrom(id string, at int64, max int) ([]byte, api.Agent, string, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rest := r.data[at:]
	end := strings.LastIndexByte(rest[:min(len(rest), max)], '\n')
	if end < 0 {
		end = strings.IndexByte(rest, '\n')
	}
	b := []byte(rest[:end+1])
	return b, api.AgentClaude, r.head(at + int64(len(b))), int64(len(r.data)), nil
}

func (r *fakeRecord) RecordHead(id string, n int64) (string, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.head(n), int64(len(r.data)), nil
}

func (r *fakeRecord) Tap(id string, f func(agent.Event)) func() { r.tap = f; return func() {} }
func (r *fakeRecord) TapRecord(id string, f func()) func()      { r.grew = f; return func() {} }

func (r *fakeRecord) add(s string) {
	r.mu.Lock()
	r.data += s
	r.mu.Unlock()
}

// What goes to B: the record from where B's cache ends (from the start, said so, if its head is
// not this record's), each event after the lines the record had then, masked.
func TestCarry(t *testing.T) {
	r := &fakeRecord{data: "a SECRET\nb\n"}
	var mu sync.Mutex
	var got []string
	out := func(e agent.Event) {
		mu.Lock()
		defer mu.Unlock()
		switch e := e.(type) {
		case agent.RecordLines:
			got = append(got, "rec"+map[bool]string{true: "!", false: ""}[e.Reset]+":"+strings.TrimSuffix(e.Data, "\n")+"@"+strconv.FormatInt(e.At, 10)+"+"+strconv.FormatInt(e.Len, 10))
		case agent.TextDelta:
			got = append(got, "text:"+e.Text)
		}
	}
	mask := func(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), "SECRET", "***")) }
	wait := func(want string) {
		t.Helper()
		for range 200 {
			mu.Lock()
			g := strings.Join(got, " ")
			mu.Unlock()
			if g == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("got %q, want %q", strings.Join(got, " "), want)
	}
	// B has the first line, its head as this record's.
	stop := carry(r, mask, t.Logf, "s", serverlink.Open{Have: 9, Head: r.head(9)}, out, nil)
	defer stop()
	wait("rec:b@9+2")
	r.add("c\n")
	r.tap(agent.TextDelta{Text: "hi"})
	wait("rec:b@9+2 rec:c@11+2 text:hi")
	r.add("d\n")
	r.grew()
	wait("rec:b@9+2 rec:c@11+2 text:hi rec:d@13+2")

	// A head not this record's: from the start, masked, said to begin again.
	got = nil
	stop2 := carry(r, mask, t.Logf, "s", serverlink.Open{Have: 9, Head: "other"}, out, nil)
	defer stop2()
	wait("rec!:a ***\nb\nc\nd@0+15")
}
