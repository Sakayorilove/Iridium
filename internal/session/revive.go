package session

// revive (internal/revive): sessions that ran at another computer, made ones that computer's
// own Iridium runs over a link. Delete with that package.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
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
		if h.meta.Machine != "" && h.meta.Agent != agents.Link {
			out = append(out, Ran{ID: id, Agent: h.meta.Agent, Machine: h.meta.Machine})
		}
	}
	return out
}

// Relink makes session id, which ran at another computer, one whose agent another Iridium runs
// (agents.Link), here: the same session, its record as it was mirrored here now the start of
// its record cache (farrecord.go), the computer's Iridium carrying it on from there.
func (m *Manager) Relink(id string) error {
	h, err := m.get(id)
	if err != nil {
		return err
	}
	h.startMu.Lock() // no start meanwhile
	defer h.startMu.Unlock()
	h.mu.Lock()
	mt := h.meta
	live := h.live || h.starting
	h.mu.Unlock()
	if mt.Machine == "" || mt.Agent == agents.Link {
		return fmt.Errorf("%s did not run at another computer", id)
	}
	if live {
		return fmt.Errorf("%s runs", id)
	}
	mirror := h.mirroredTranscript()
	h.recMu.Lock()
	err = func() error {
		if mirror == "" {
			return nil
		}
		dst := filepath.Join(h.dir, fileFarRecord)
		if err := copyFile(mirror, dst); err != nil {
			return err
		}
		f, err := os.Open(dst)
		if err != nil {
			return err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		sum := sha256.New()
		if _, err := io.CopyN(sum, f, min(HeadSize, fi.Size())); err != nil && err != io.EOF {
			return err
		}
		b, _ := json.Marshal(farMeta{At: fi.Size(), Head: hex.EncodeToString(sum.Sum(nil)), Kind: mt.Agent})
		return os.WriteFile(filepath.Join(h.dir, fileFarMeta), b, 0o600)
	}()
	h.recMu.Unlock()
	if err != nil {
		return err
	}
	h.mu.Lock()
	mt = h.meta
	mt0Agent := mt.Agent
	mt.Agent, mt.Machine = agents.Link, ""
	if err := writeJSON(filepath.Join(h.dir, fileMeta), mt); err != nil {
		h.mu.Unlock()
		return err
	}
	h.meta = mt
	h.farKind = mt0Agent
	h.drv = h.m.newDriver(agents.Link, h.onEvent) // no process: nothing holds the old one
	h.file, h.end, h.said = nil, 0, cached{}
	h.mu.Unlock()
	h.carryMarker(mt0Agent)
	h.logf("revive: run by the Iridium of the computer it ran at, over a link")
	h.readTranscript()
	h.publish()
	return nil
}

// carryMarker gives h, relinked, the shown marker it had as a session of kind was: the marker is
// kept by kind and session, and without it h is archived, and in no channel's turns.
func (h *Hosted) carryMarker(was api.Agent) {
	if was == "" || was == agents.Link {
		return
	}
	st := h.m.o.Store
	for _, k := range h.keys() {
		if _, ok, err := st.ShownRow(string(agents.Link), k); err != nil || ok {
			continue
		}
		r, ok, err := st.ShownRow(string(was), k)
		if err != nil || !ok {
			continue
		}
		if r.Shown {
			_, err = st.Show(string(agents.Link), k)
		} else {
			err = st.Hide(string(agents.Link), k, r.Size, r.QuietUntil)
		}
		if err != nil {
			h.logf("revive: its shown marker: %v", err)
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
