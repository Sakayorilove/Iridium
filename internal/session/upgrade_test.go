package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
	"github.com/kumoSleeping/iridium/internal/harness"
	"github.com/kumoSleeping/iridium/internal/store"
)

// namer is a channel that names a model of no provider as its provider's now.
type namer struct{}

func (namer) Agent() api.Agent  { return api.AgentCodex }
func (namer) Bind(harness.Host) {}
func (namer) ModelNow(kept string) string {
	if kept == "old" {
		return "p/old"
	}
	return kept
}

// A model kept as an older Iridium named it is named as its agent's channel says it now: a
// session's (its settings, its session.json, its state) and a role's; another agent's stays.
func TestUpgradeModels(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(_ *config.Config, o *Options) { o.Channels = harness.Set{api.AgentCodex: namer{}} })
	id, err := r.m.Create(bg, api.NewSession{Agent: api.AgentCodex, Cwd: r.cwd, Model: "old"}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.m.Create(bg, api.NewSession{Agent: api.AgentPi, Cwd: r.cwd, Model: "old"}, "网页")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []store.Role{{ID: "r1", Name: "a", Agent: "codex", Model: "old"}, {ID: "r2", Name: "b", Agent: "pi", Model: "old"}} {
		if err := r.store.PutRole(role); err != nil {
			t.Fatal(err)
		}
	}
	n, err := r.m.UpgradeModels()
	if err != nil || n != 2 {
		t.Fatalf("changed %d: %v", n, err)
	}
	if st, _ := r.m.State(id); st.Pick != "p/old" {
		t.Errorf("state: %q", st.Pick)
	}
	if s, _ := r.store.Settings(id); s.Model != "" && s.Model != "p/old" {
		t.Errorf("settings: %q", s.Model)
	}
	var mt meta
	b, _ := os.ReadFile(filepath.Join(r.cfg.StatePath(), "hold", id, fileMeta))
	if json.Unmarshal(b, &mt) != nil || mt.Model != "p/old" {
		t.Errorf("session.json: %s", b)
	}
	if st, _ := r.m.State(other); st.Pick != "old" {
		t.Errorf("another agent's: %q", st.Pick)
	}
	roles, _ := r.store.Roles()
	for _, role := range roles {
		if want := map[string]string{"r1": "p/old", "r2": "old"}[role.ID]; role.Model != want {
			t.Errorf("role %s: %q", role.ID, role.Model)
		}
	}
	if n, _ := r.m.UpgradeModels(); n != 0 {
		t.Errorf("again: %d", n)
	}
}
