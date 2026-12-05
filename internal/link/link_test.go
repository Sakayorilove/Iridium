package link

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
)

// fakeLocal is a Local that does nothing.
type fakeLocal struct{}

func (fakeLocal) Peer(app, name string) (string, error) { return "app", nil }
func (fakeLocal) Origin() string                        { return "" }
func (fakeLocal) Back(string, string, []api.PairLogin) (string, string, error) {
	return "app", "tok", nil
}
func (fakeLocal) Face() []byte                  { return nil }
func (fakeLocal) OfferFace(Offer) []byte        { return nil }
func (fakeLocal) PeerFace(string, []byte) error { return nil }

// The links kept: 0600, TOKEN and all, read back as written; given out with no TOKEN.
func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", FileName)
	m, err := New(path, fakeLocal{}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	l, err := Check(NewLink{URL: "http://127.0.0.1:1", Token: "ir_TOPSECRETTOKEN", Offered: []OfferState{{Agent: api.AgentClaude}}})
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	m.OnTokens = func() { told++ }
	v, err := m.Add(l)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the file: %v %v", fi, err)
	}
	for _, x := range []any{v, m.List()} {
		b, _ := json.Marshal(x)
		if strings.Contains(string(b), "TOPSECRET") || strings.Contains(strings.ToLower(string(b)), "token") {
			t.Errorf("given out: %s", b)
		}
	}
	if m.Tokens()[l.ID] != "ir_TOPSECRETTOKEN" || told != 1 {
		t.Errorf("tokens: %v, told %d", m.Tokens(), told)
	}
	again, err := New(path, fakeLocal{}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.List(); len(got) != 1 || got[0].ID != l.ID || got[0].Offered[0].Login != "claude" {
		t.Errorf("read back: %+v", got)
	}
	if k, ok := again.get(l.ID); !ok || k.Token != "ir_TOPSECRETTOKEN" {
		t.Errorf("kept: %+v", k)
	}
	if err := m.Remove("nosuch"); !errors.Is(err, ErrNoLink) {
		t.Errorf("remove none: %v", err)
	}
	if err := m.Remove(l.ID); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "TOPSECRET") || told != 2 {
		t.Errorf("after removing: %s, told %d", b, told)
	}
}
