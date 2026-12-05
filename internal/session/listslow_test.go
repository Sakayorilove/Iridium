package session

import (
	"context"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
)

// A slow session list never holds back what an agent writes. The list is built again as a turn
// begins and ends and as a record grows; with a few hundred sessions a build took over a second
// on the main instance (2026-12-06), and one built on a session's output loop held its turn's
// words and end for minutes while other sessions kept asking for it: an agent's replies came
// to its channel all at once, its turns ended long after.
func TestSlowListHoldsNoOutput(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	id, err := r.m.Create(context.Background(), api.NewSession{Agent: api.AgentClaude, Cwd: r.cwd, Text: "hello"}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	r.waitState(id, "the first reply", func(s *api.SessionState) bool {
		return s.Status == api.StatusIdle && s.Last != nil && s.Last.Text == "ok: hello"
	})
	// Each build of the list from now on takes 3 s (List asks where a session was started).
	r.m.SetChannelOf(func(string) ([]api.ChannelAgent, []string) { return nil, nil })
	r.m.SetSpawned(func(string) *api.Spawned {
		time.Sleep(3 * time.Second)
		return nil
	})
	r.m.PublishList() // one being built as the message goes
	start := time.Now()
	if _, err := r.m.Send(context.Background(), id, "again", "网页"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("sending took %v", took)
	}
	for {
		s, err := r.m.State(id)
		if err != nil {
			t.Fatal(err)
		}
		if s.Status == api.StatusIdle && s.Last != nil && s.Last.Text == "ok: again" {
			break
		}
		if time.Since(start) > 1500*time.Millisecond {
			t.Fatalf("the reply and the turn's end were held back by the list: %+v, last %+v", s.Status, s.Last)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
