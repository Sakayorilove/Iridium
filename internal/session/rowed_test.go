package session

import (
	"context"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
)

type fixedFound []api.Session

func (f fixedFound) Sessions(context.Context) ([]api.Session, error) { return f, nil }

// Rowed: a session found on disk has a row of its own, not a subagent, not one at another
// computer nobody opened, not one gone from disk (the upgrade of 0.2.110 archives the channels
// the move of 0.2.109 made for those).
func TestRowed(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(_ *config.Config, o *Options) {
		o.Discovery = fixedFound{{ID: "plain", Agent: api.AgentClaude}, {ID: "agent-sub", Agent: api.AgentClaude, Subagent: true, Parent: "plain"}, {ID: "far", Agent: api.AgentDsh, Machine: "m"}}
	})
	rowed, err := r.m.Rowed(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"plain": true, "agent-sub": false, "far": false, "gone": false} {
		if rowed(id) != want {
			t.Errorf("%s: rowed %v, want %v", id, !want, want)
		}
	}
}

// A session started for a channel and in it no longer is listed: the page lists it among the
// sessions in no channel (会话).
func TestLeftSessionListed(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(_ *config.Config, o *Options) {
		o.Discovery = fixedFound{{ID: "left", Agent: api.AgentClaude}}
	})
	r.m.SetSpawned(func(string) *api.Spawned { return &api.Spawned{Channel: "room"} })
	r.m.SetChannelOf(func(string) ([]api.ChannelAgent, []string) { return nil, nil })
	list, err := r.m.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "left" {
		t.Errorf("listed %+v", list)
	}
}
