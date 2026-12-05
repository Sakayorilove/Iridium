package session

import (
	"context"
	"slices"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
)

type fixedFound []api.Session

func (f fixedFound) Sessions(context.Context) ([]api.Session, error) { return f, nil }

// A channel made for a session with no row of its own (a subagent, one gone from disk) is no row
// either: the move of the old sessions made one for each (v0.2.97), listed as folders nobody had.
func TestRowlessOwnChannels(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(_ *config.Config, o *Options) {
		o.Discovery = fixedFound{{ID: "plain", Agent: api.AgentClaude}, {ID: "agent-sub", Agent: api.AgentClaude, Subagent: true, Parent: "plain"}, {ID: "far", Agent: api.AgentDsh, Machine: "m"}}
	})
	for s, ch := range map[string]string{"plain": "ch-plain", "agent-sub": "ch-sub", "gone": "ch-gone", "far": "ch-far"} {
		if err := r.store.Keep("own:"+s, ch); err != nil {
			t.Fatal(err)
		}
	}
	r.m.SetChannels(func() []api.Session {
		return []api.Session{{ID: "ch-plain"}, {ID: "ch-sub"}, {ID: "ch-gone"}, {ID: "ch-far"}, {ID: "ch-made"}}
	}, func(string) (api.Session, bool) { return api.Session{}, false })
	list, err := r.m.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	if want := []string{"agent-sub", "ch-made", "ch-plain", "far", "plain"}; !slices.Equal(ids, want) {
		t.Errorf("listed %v, want %v", ids, want)
	}
}

// A session started for a channel that is in it no longer is no row: an agent is a member of its
// channel, no conversation beside it. One still in it is listed (the page folds it under the
// channel), and so is one people named or one with a channel of its own.
func TestLeftSessionsAreNoRows(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(_ *config.Config, o *Options) {
		o.Discovery = fixedFound{{ID: "left", Agent: api.AgentClaude}, {ID: "in", Agent: api.AgentClaude}, {ID: "named", Agent: api.AgentClaude}, {ID: "own", Agent: api.AgentClaude}, {ID: "plain", Agent: api.AgentClaude}}
	})
	r.m.SetSpawned(func(id string) *api.Spawned {
		if id == "plain" {
			return nil
		}
		return &api.Spawned{Channel: "room"}
	})
	r.m.SetChannelOf(func(id string) ([]api.ChannelAgent, []string) {
		if id == "in" {
			return nil, []string{"room"}
		}
		return nil, nil
	})
	if err := r.store.SetName("named", "a name"); err != nil {
		t.Fatal(err)
	}
	if err := r.store.Keep("own:"+"own", "ch-own"); err != nil {
		t.Fatal(err)
	}
	list, err := r.m.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	if want := []string{"in", "named", "own", "plain"}; !slices.Equal(ids, want) {
		t.Errorf("listed %v, want %v", ids, want)
	}
}
