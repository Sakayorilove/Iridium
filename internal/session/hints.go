package session

import (
	"slices"
	"strings"
	"sync"

	"github.com/kumoSleeping/iridium/internal/ctx/assemble"
)

// Lines of Iridium's own waiting for a session's agent (kumo, 2026-12-01): said after the next
// message it is given, once, whatever that message says, and kept in what it was given as that
// message's are (given.go; a channel's, by the server: TakeHints there). A credential a person
// stored from the session's composer is one (assemble.SecretStored). Not kept across a restart of
// the daemon.

// hints are the lines waiting, by session, each by its key (a credential's name: stored again,
// told once, as it is now).
type hints struct {
	mu sync.Mutex
	by map[string][]hint
}

type hint struct {
	key  string
	line assemble.Injection
}

// Hint keeps line, by key, for session id's agent: after the next message it is given.
func (m *Manager) Hint(id, key string, line assemble.Injection) {
	m.hints.mu.Lock()
	defer m.hints.mu.Unlock()
	if m.hints.by == nil {
		m.hints.by = map[string][]hint{}
	}
	hs := slices.DeleteFunc(m.hints.by[id], func(h hint) bool { return h.key == key })
	m.hints.by[id] = append(hs, hint{key: key, line: line})
}

// TakeHints are the lines waiting for session id's agent, as one, gone from here; false: none.
func (m *Manager) TakeHints(id string) (assemble.Injection, bool) {
	m.hints.mu.Lock()
	hs := m.hints.by[id]
	delete(m.hints.by, id)
	m.hints.mu.Unlock()
	if len(hs) == 0 {
		return assemble.Injection{}, false
	}
	in := hs[0].line
	for _, h := range hs[1:] {
		in = in.Then(h.line)
	}
	return in, true
}

// hintsAfter: a message of words takes the lines waiting after it, unless it is a command
// (/compact…) or a channel's message (#n…), whose lines the server puts in (TakeHints).
func hintsAfter(words string) bool {
	return !strings.HasPrefix(words, "/") && !channelTurn.MatchString(words)
}
