package session

import (
	"sync"

	"github.com/kumoSleeping/iridium/internal/agent"
)

// watchers hear sessions' agents beside the sessions themselves: an agent driven for another
// Iridium's channel has its events carried there (docs/link.md "无转发").
type watchers struct {
	mu sync.Mutex
	n  int
	by map[string]map[int]func(agent.Event)
	// grew: TapRecord's, by session.
	grew map[string]map[int]func()
}

// Tap tells f each event of session id's agent, live (none replayed), before the session
// takes it, till the func it returns is called. f must not block.
func (m *Manager) Tap(id string, f func(agent.Event)) (stop func()) {
	w := &m.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.by == nil {
		w.by = map[string]map[int]func(agent.Event){}
	}
	if w.by[id] == nil {
		w.by[id] = map[int]func(agent.Event){}
	}
	w.n++
	n := w.n
	w.by[id][n] = f
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.by[id], n)
		if len(w.by[id]) == 0 {
			delete(w.by, id)
		}
	}
}

func (w *watchers) tell(id string, e agent.Event) {
	w.mu.Lock()
	fs := make([]func(agent.Event), 0, len(w.by[id]))
	for _, f := range w.by[id] {
		fs = append(fs, f)
	}
	w.mu.Unlock()
	for _, f := range fs {
		f(e)
	}
}
