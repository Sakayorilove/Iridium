package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
)

// A session of the kind kept for another Iridium's agent before 0.2.108 is not hosted: it is
// told (Legacies) for the server to keep as that Iridium's, and let go of, put aside.
func TestLegacyLink(t *testing.T) {
	t.Parallel()
	const id = "11111111-2222-3333-4444-555555555555"
	var hold string
	r := newRig(t, func(c *config.Config, o *Options) {
		hold = filepath.Join(c.StatePath(), "hold", id)
		os.MkdirAll(hold, 0o700)
		os.WriteFile(filepath.Join(hold, fileMeta), []byte(`{"id":"`+id+`","agent":"link","cwd":"/x","created":1}`), 0o600)
		os.WriteFile(filepath.Join(hold, "far-record.json"), []byte(`{"at":1,"head":"h","kind":"claude"}`), 0o600)
	})
	if _, err := r.m.State(id); err == nil {
		t.Fatal("hosted")
	}
	ls := r.m.Legacies()
	if len(ls) != 1 || ls[0].ID != id || ls[0].Kind != api.AgentClaude {
		t.Fatalf("legacies: %+v", ls)
	}
	if err := r.m.Release(id); err != nil {
		t.Fatal(err)
	}
	if len(r.m.Legacies()) != 0 {
		t.Fatal("still told")
	}
	if _, err := os.Stat(hold); !os.IsNotExist(err) {
		t.Fatalf("its directory left: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(hold)), "released", id, fileMeta)); err != nil {
		t.Fatalf("not put aside: %v", err)
	}
}
