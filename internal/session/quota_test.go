package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
	"github.com/kumoSleeping/iridium/internal/hub"
)

// A session that ran at another computer, by an Iridium before this one, has no quota of this
// computer's: what it says is not kept, and what was kept of its login before is dropped as the
// quota is read again.
func TestQuotaOfThisComputerAlone(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.StateDir = t.TempDir()
	m := &Manager{o: Options{Config: cfg, Hub: hub.New(), Logf: t.Logf}, hosted: map[string]*Hosted{}, quota: map[string]api.AgentQuota{}}
	here := &Hosted{m: m, id: "here", meta: meta{ID: "here", Agent: api.AgentCodex}, live: true}
	there := &Hosted{m: m, id: "there", meta: meta{ID: "there", Agent: api.AgentCodex, Machine: "m1"}, live: true}
	m.hosted["here"], m.hosted["there"] = here, there
	here.setQuota(&agent.Usage{Windows: []api.QuotaWindow{{Group: "session", Percent: 10}}}, nil)
	there.setQuota(&agent.Usage{Windows: []api.QuotaWindow{{Group: "session", Percent: 90}}}, nil)

	if got := m.Quota().Agents; len(got) != 1 || got[0].Windows[0].Percent != 10 || !got[0].Live {
		t.Fatalf("windows %+v, want this computer's alone", got)
	}
	if q, err := m.QuotaOf("there"); err != nil || q != nil {
		t.Fatalf("the one that ran elsewhere: %+v %v", q, err)
	}

	// What an Iridium before kept of another computer's login is not read.
	if err := os.WriteFile(filepath.Join(cfg.StatePath(), fileQuota), []byte(`[{"agent":"codex","windows":[{"group":"session","percent":10}]},{"agent":"codex","machine":"m1","windows":[{"group":"session","percent":90}]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	m2 := &Manager{o: m.o, hosted: map[string]*Hosted{}, quota: map[string]api.AgentQuota{}}
	m2.loadQuota()
	if got := m2.Quota().Agents; len(got) != 1 || got[0].Windows[0].Percent != 10 {
		t.Fatalf("loaded %+v", got)
	}
}

// A read of Claude's that lacks a window (agent.Usage.Partial) keeps the one read before, marked,
// in GET internal/quota and across a restart.
func TestQuotaPartialReadKept(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.StateDir = t.TempDir()
	m := &Manager{o: Options{Config: cfg, Hub: hub.New(), Logf: t.Logf}, hosted: map[string]*Hosted{}, quota: map[string]api.AgentQuota{}}
	h := &Hosted{m: m, id: "a", meta: meta{ID: "a", Agent: api.AgentClaude}, live: true, account: "user@example.com", plan: "Claude Max"}
	m.hosted["a"] = h
	later := time.Now().Add(48 * time.Hour).UnixMilli()
	h.setQuota(&agent.Usage{Plan: "max", Windows: []api.QuotaWindow{{Group: "session", Percent: 10, ResetsAt: later}, {Group: "weekly", Percent: 50, ResetsAt: later}}}, nil)
	h.setQuota(&agent.Usage{Plan: "max", Partial: true, Windows: []api.QuotaWindow{{Group: "weekly", Percent: 51, ResetsAt: later}}}, nil)
	check := func(m *Manager) {
		t.Helper()
		got := m.Quota().Agents
		if len(got) != 1 || len(got[0].Windows) != 2 || got[0].PlanType != "max" {
			t.Fatalf("quota %+v", got)
		}
		s, w := got[0].Windows[0], got[0].Windows[1]
		if !s.Cached || s.Percent != 10 || s.At == 0 || w.Cached || w.Percent != 51 {
			t.Fatalf("windows %+v", got[0].Windows)
		}
	}
	check(m)
	m2 := &Manager{o: m.o, hosted: map[string]*Hosted{}, quota: map[string]api.AgentQuota{}}
	m2.loadQuota()
	check(m2)
}
