package session

// Sessions this Iridium no longer hosts, as another Iridium runs them now (docs/link.md "会话接口"):
// those that ran at another computer's executor, which that computer's own Iridium carries on
// (revive, internal/revive), and those of the kind this one had for another Iridium's agent
// before 0.2.108 ("link"). Each is let go of here (Release); the server keeps it as that
// Iridium's. Delete with internal/revive once every instance is past 0.2.108.

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
)

// legacyLink is the kind of the sessions this Iridium had for another Iridium's agent before
// 0.2.108: its driver forwarded to that Iridium.
const legacyLink api.Agent = "link"

// Ran is a session that ran at another computer: its ID, its agent's kind, the computer (its
// app ID).
type Ran struct {
	ID      string
	Agent   api.Agent
	Machine string
}

// RanElsewhere is every hosted session that ran at another computer.
func (m *Manager) RanElsewhere() []Ran {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Ran
	for id, h := range m.hosted {
		if h.meta.Machine != "" {
			out = append(out, Ran{ID: id, Agent: h.meta.Agent, Machine: h.meta.Machine})
		}
	}
	return out
}

// Legacy is a session of the kind this Iridium had for another Iridium's agent before 0.2.108:
// its ID, that agent's kind as it was last told. Not hosted: Load leaves it.
type Legacy struct {
	ID   string
	Kind api.Agent
}

// Legacies are the sessions of that kind Load found, till each is let go of (Release).
func (m *Manager) Legacies() []Legacy {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Legacy(nil), m.legacy...)
}

// legacyOf is what Load keeps of session mt, of that kind, in dir.
func legacyOf(mt meta, dir string) Legacy {
	var far struct {
		Kind api.Agent `json:"kind"`
	}
	_ = readJSONFile(filepath.Join(dir, "far-record.json"), &far)
	return Legacy{ID: mt.ID, Kind: far.Kind}
}

// Release lets go of session id here, another Iridium's now: its agent here stopped, its
// directory put aside (released/, beside the hold directories), no more a session of this one's.
func (m *Manager) Release(id string) error {
	m.mu.Lock()
	h := m.hosted[id]
	legacy := -1
	for i, l := range m.legacy {
		if l.ID == id {
			legacy = i
		}
	}
	if legacy >= 0 {
		m.legacy = append(m.legacy[:legacy], m.legacy[legacy+1:]...)
	}
	m.mu.Unlock()
	if h == nil && legacy < 0 {
		return ErrNotFound
	}
	if h != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_ = m.Stop(ctx, id)
		cancel()
		m.mu.Lock()
		delete(m.hosted, id)
		m.mu.Unlock()
	}
	m.putAside(id, h == nil || h.meta.Machine == "")
	m.publishList()
	return nil
}

// putAside moves session id's directory aside, its holder here stopped first if it has one.
func (m *Manager) putAside(id string, here bool) {
	unit := m.o.UnitPrefix + id
	dir := filepath.Join(m.holdRoot(), id)
	if l := m.o.Launcher; l != nil && here {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = l.Stop(ctx, unit)
		for ctx.Err() == nil {
			if st, err := l.State(ctx, unit); err != nil || !st.Exists {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		cancel()
	}
	aside := filepath.Join(filepath.Dir(m.holdRoot()), "released")
	if err := os.MkdirAll(aside, 0o700); err != nil {
		m.o.Logf("session %s: putting it aside: %v", id, err)
		return
	}
	if err := os.Rename(dir, filepath.Join(aside, id)); err != nil && !os.IsNotExist(err) {
		m.o.Logf("session %s: putting it aside: %v", id, err)
	}
}
