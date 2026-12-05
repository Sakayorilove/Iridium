package session

// Sessions this Iridium no longer hosts, as another Iridium runs them now (docs/link.md "复活"):
// those that ran at another computer's executor, which that computer's own Iridium carries on
// (revive, internal/revive). Each is let go of here (Release); the server keeps it as that
// Iridium's. Delete with internal/revive once every instance is past 0.2.108.

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/platform"
)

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

// Release lets go of session id here, another Iridium's now: its agent here stopped, its
// directory put aside (PutAside), no more a session of this one's.
func (m *Manager) Release(id string) error {
	h, err := m.get(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	_ = m.Stop(ctx, id)
	cancel()
	m.mu.Lock()
	delete(m.hosted, id)
	m.mu.Unlock()
	l := m.o.Launcher
	if h.meta.Machine != "" { // its holder was at that computer, none here
		l = nil
	}
	if err := PutAside(m.o.Config.StatePath(), l, m.o.UnitPrefix+id, id); err != nil {
		m.o.Logf("session %s: putting it aside: %v", id, err)
	}
	m.publishList()
	return nil
}

// HoldRoot is where the sessions an Iridium of state directory state hosts are kept, a directory
// each named by its ID, what it is in MetaFile there.
func HoldRoot(state string) string { return filepath.Join(state, "hold") }

// MetaFile is the file of a session's directory that says what it is.
const MetaFile = fileMeta

// PutAside moves hosted session id's directory aside (released/, beside the hold directories),
// its holder unit stopped first (and waited for) where l is not nil.
func PutAside(state string, l platform.Launcher, unit, id string) error {
	if l != nil {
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
	aside := filepath.Join(state, "released")
	if err := os.MkdirAll(aside, 0o700); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(HoldRoot(state), id), filepath.Join(aside, id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
