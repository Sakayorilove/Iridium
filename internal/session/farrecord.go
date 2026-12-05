package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
)

// The record cache (docs/link.md "记录缓存"): a session whose agent another Iridium runs
// (agents.Link) reads its record from a cache of that Iridium's record, kept in its hold
// directory. The record there is the only one: the cache is only ever appended to from it
// (agent.RecordLines, carried with the agent's events and so replayed with them), may be thrown
// away whole, and is fetched again from where it ends, or whole if that record's start is not
// what it was.

const (
	fileFarRecord = "far-record"      // the lines, as they came (masked there)
	fileFarMeta   = "far-record.json" // farMeta
)

// farMeta is how far the cache has that record.
type farMeta struct {
	At   int64     `json:"at"`   // where in that record what the cache has ends
	Head string    `json:"head"` // that record's first bytes' hash (agent.RecordLines.Head)
	Kind api.Agent `json:"kind"` // that agent's kind: the format the lines are in
}

func (h *Hosted) farMeta() farMeta {
	var m farMeta
	_ = readJSONFile(filepath.Join(h.dir, fileFarMeta), &m)
	return m
}

// FarHave is how far session id's record cache goes, and its record's head: what is asked for
// next (link.Open). Nothing for a session of no such kind.
func (m *Manager) FarHave(id string) (at int64, head string) {
	h, err := m.get(id)
	if err != nil || h.meta.Agent != agents.Link {
		return 0, ""
	}
	h.recMu.Lock()
	defer h.recMu.Unlock()
	fm := h.farMeta()
	if fi, err := os.Stat(filepath.Join(h.dir, fileFarRecord)); err != nil || fm.Head == "" {
		return 0, ""
	} else if fi.Size() == 0 {
		return 0, ""
	}
	return fm.At, fm.Head
}

// farRecord adds e to the record cache: only what begins where the cache ends (a line replayed
// or come again is had already), or all again on Reset.
func (h *Hosted) farRecord(e agent.RecordLines) {
	h.recMu.Lock()
	fm := h.farMeta()
	path := filepath.Join(h.dir, fileFarRecord)
	flag := os.O_WRONLY | os.O_APPEND | os.O_CREATE
	switch {
	case e.Reset && e.At == 0:
		flag |= os.O_TRUNC
		fm = farMeta{}
	case e.At != fm.At:
		h.recMu.Unlock()
		return
	}
	kindWas := fm.Kind
	err := func() error {
		f, err := os.OpenFile(path, flag, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(e.Data); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fm = farMeta{At: e.At + e.Len, Head: e.Head, Kind: e.Kind}
		b, _ := json.Marshal(fm)
		return os.WriteFile(filepath.Join(h.dir, fileFarMeta), b, 0o600)
	}()
	h.recMu.Unlock()
	if err != nil {
		h.logf("record cache: %v", err)
		return
	}
	h.mu.Lock()
	if e.Kind != "" {
		h.farKind = e.Kind
	}
	if e.Reset || kindWas != e.Kind {
		h.file, h.end, h.said = nil, 0, cached{} // read again, from its start, in its format
	}
	h.mu.Unlock()
	h.readTranscript()
}

// recordKind is the kind whose format the session's record is in: its agent's, or for one
// another Iridium runs, that agent's (Link when not known yet).
func (h *Hosted) recordKind() api.Agent {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.meta.Agent != agents.Link {
		return h.meta.Agent
	}
	if _, ok := agents.Get(h.farKind); ok && h.farKind != "" && h.farKind != agents.Link {
		return h.farKind
	}
	return h.meta.Agent
}

// farTranscript is the record cache's file, "" while it has nothing.
func (h *Hosted) farTranscript() string {
	path := filepath.Join(h.dir, fileFarRecord)
	if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
		return ""
	}
	return path
}

// HeadSize is how much of a record's start its head is the hash of.
const HeadSize = 4096

// RecordFrom is what session id's record (this computer's) has from at: whole lines, at most
// about max bytes of them (one longer line whole); its kind, its head as it is up to the end of
// what is given, and its size now. Nothing yet: no bytes. ErrNotFound: no such session.
func (m *Manager) RecordFrom(id string, at int64, max int) (b []byte, kind api.Agent, head string, size int64, err error) {
	f, err := m.readable(id)
	if err != nil {
		return nil, "", "", 0, err
	}
	st, err := m.State(id)
	if err != nil {
		return nil, "", "", 0, err
	}
	kind = st.Agent
	if f == nil {
		return nil, kind, "", 0, nil
	}
	file, err := os.Open(f.Path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, kind, "", 0, nil
	}
	if err != nil {
		return nil, kind, "", 0, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return nil, kind, "", 0, err
	}
	size = fi.Size()
	if at < size {
		b, err = wholeLines(file, at, size, max)
		if err != nil {
			return nil, kind, "", size, err
		}
	}
	head, err = headOf(file, min(HeadSize, at+int64(len(b))))
	return b, kind, head, size, err
}

// RecordHead is the hash of session id's record's first n bytes (at most HeadSize), and its
// size: whether a cache that has n bytes of it has this record's start.
func (m *Manager) RecordHead(id string, n int64) (string, int64, error) {
	f, err := m.readable(id)
	if err != nil || f == nil {
		return "", 0, err
	}
	file, err := os.Open(f.Path())
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return "", 0, err
	}
	if n > fi.Size() {
		return "", fi.Size(), nil
	}
	h, err := headOf(file, min(HeadSize, n))
	return h, fi.Size(), err
}

// wholeLines reads from at what ends in a newline: up to about max bytes, or a line longer than
// that whole; nothing if no newline comes before size.
func wholeLines(r io.ReaderAt, at, size int64, max int) ([]byte, error) {
	n := min(int64(max), size-at)
	for {
		b := make([]byte, n)
		k, err := r.ReadAt(b, at)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		b = b[:k]
		if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
			return b[:i+1], nil
		}
		if at+int64(k) >= size {
			return nil, nil // a line not whole yet
		}
		n = min(n*2, size-at)
	}
}

func headOf(r io.ReaderAt, n int64) (string, error) {
	b := make([]byte, n)
	k, err := r.ReadAt(b, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	sum := sha256.Sum256(b[:k])
	return hex.EncodeToString(sum[:]), nil
}

// TapRecord tells f each time session id's record is seen to have grown, till the func it
// returns is called. f must not block.
func (m *Manager) TapRecord(id string, f func()) (stop func()) {
	w := &m.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grew == nil {
		w.grew = map[string]map[int]func(){}
	}
	if w.grew[id] == nil {
		w.grew[id] = map[int]func(){}
	}
	w.n++
	n := w.n
	w.grew[id][n] = f
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.grew[id], n)
		if len(w.grew[id]) == 0 {
			delete(w.grew, id)
		}
	}
}

func (w *watchers) tellGrew(id string) {
	w.mu.Lock()
	fs := make([]func(), 0, len(w.grew[id]))
	for _, f := range w.grew[id] {
		fs = append(fs, f)
	}
	w.mu.Unlock()
	for _, f := range fs {
		f()
	}
}
