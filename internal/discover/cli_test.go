package discover

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
)

// The CLI agents run in web terminals (CLI 补发统计): by IRIDIUM_TERM, or under a terminal's own
// process; with their subagents' transcripts; never one of Iridium's own, nor one in no terminal.
func TestCLIInTerminals(t *testing.T) {
	r := newRig(t)
	rollout := filepath.Join(r.home, ".codex", "sessions", "2026", "01", "01", "rollout-2026-01-01T00-00-00-"+idCodex+".jsonl")
	started := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	// Claude resumed in t-00aa: its environment says so.
	r.procs.set(100, &fakeProc{Stat: Stat{PPid: 1, Started: started}, argv: []string{"claude", "--resume", idA}, env: []string{"IRIDIUM_TERM=t-00aa"}})
	// Codex under t-00bb's shell (900), its environment silent (a terminal from before it).
	r.procs.set(900, &fakeProc{Stat: Stat{PPid: 1}, argv: []string{"/bin/bash", "-l"}, exe: "/bin/bash"})
	r.procs.set(901, &fakeProc{Stat: Stat{PPid: 900}, argv: []string{"/opt/codex/bin/codex"}, exe: "/opt/codex/bin/codex", files: []string{rollout}})
	// Iridium's own Claude, started where a terminal's variable was set: not a CLI of a terminal.
	r.procs.set(300, &fakeProc{Stat: Stat{PPid: 1}, argv: []string{"claude", "-p"}, env: []string{"IRIDIUM_SESSION=" + idC, "IRIDIUM_TERM=t-00cc"}})
	// One in no terminal.
	r.procs.set(400, &fakeProc{Stat: Stat{PPid: 1}, argv: []string{"claude", "--resume", idB}})

	var mu sync.Mutex
	var got [][]CLI
	r.x.Scan() // before SetCLI: no one told
	r.x.SetCLI(func() map[int]string { return map[int]string{900: "t-00bb"} }, func(cs []CLI) {
		mu.Lock()
		got = append(got, cs)
		mu.Unlock()
	})
	r.x.Scan()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("told %d times", len(got))
	}
	by := map[string]CLI{}
	for _, c := range got[0] {
		by[c.Session] = c
	}
	if c := by[idA]; c.Term != "t-00aa" || c.Agent != api.AgentClaude || c.PID != 100 || !c.Started.Equal(started) || filepath.Base(c.Path) != idA+".jsonl" {
		t.Errorf("claude: %+v", c)
	}
	if c := by[idTask]; c.Term != "t-00aa" || c.PID != 100 || filepath.Base(filepath.Dir(c.Path)) != "subagents" {
		t.Errorf("its subagent: %+v", c)
	}
	if c := by[idCodex]; c.Term != "t-00bb" || c.Agent != api.AgentCodex || c.Path != rollout {
		t.Errorf("codex: %+v", c)
	}
	for _, id := range []string{idB, idC} {
		if _, ok := by[id]; ok {
			t.Errorf("%s told", id)
		}
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	t.Logf("told: %v", keys)
}
