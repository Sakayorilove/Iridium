package session

import "context"

// Rowed says whether a session has a row of its own in the list: Iridium hosts it, or it was
// found on disk, is no subagent, and is this computer's or one a person opened (ownOf). For the
// upgrade of 0.2.111 (server.noOwn): a channel the move of 0.2.109 made for a session with no
// row was kept out of the list by List, and is archived in its place. An error: the sessions on
// disk are not known now.
func (m *Manager) Rowed(ctx context.Context) (func(id string) bool, error) {
	over, err := m.o.Store.Overlays()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	hosted := make([]*Hosted, 0, len(m.hosted))
	for _, h := range m.hosted {
		hosted = append(hosted, h)
	}
	m.mu.Unlock()
	row := map[string]bool{}
	for _, h := range hosted {
		row[h.id], row[h.discoveredAs()] = true, true
	}
	if m.o.Discovery != nil {
		found, err := m.o.Discovery.Sessions(ctx)
		if err != nil {
			return nil, err
		}
		for _, s := range found {
			row[s.ID] = row[s.ID] || (!s.Subagent && (s.Machine == "" || ownOf(s, over[s.ID])))
		}
	}
	return func(id string) bool { return row[id] }, nil
}
