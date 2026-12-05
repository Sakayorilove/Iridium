package server

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/channel"
	serverlink "github.com/kumoSleeping/iridium/internal/link"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// A message naming its file by another session's reference (its agent's: a picture uploaded
// into it) names it by a link of its own after the upgrade, found under the channel; each step
// is done once.
func TestUpgradeFileRefs(t *testing.T) {
	t.Parallel()
	b := start(t)
	ch := b.create(200, "web", api.NewSession{Agent: api.AgentClaude, Cwd: b.work, Text: "first"})
	b.waitReply("web", ch, "ok: first")
	agent := b.agentOf(ch)
	p := filepath.Join(b.work, "pic.png")
	if err := os.WriteFile(p, []byte("\x89PNG\r\n\x1a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := b.s.files.Attach(agent, p)
	if err != nil {
		t.Fatal(err)
	}
	if b.s.knownRef(ch, f.Ref) {
		t.Fatal("known under the channel before")
	}
	d, _ := json.Marshal(channel.Data{Files: []api.FileRef{f}})
	seq, _, err := b.s.st.AddChannelMessage(store.ChannelMessage{Channel: ch, Kind: channel.KindUser, Text: "look", Data: string(d)})
	if err != nil {
		t.Fatal(err)
	}
	// As the first start past them: started already, so its marks taken back.
	for _, u := range upgrades {
		_ = b.s.st.Keep(upgradePrefix+u.name, "")
	}
	b.s.upgrade()
	m, _, err := b.s.st.ChannelMessage(ch, seq)
	if err != nil {
		t.Fatal(err)
	}
	var got channel.Data
	if json.Unmarshal([]byte(m.Data), &got) != nil || len(got.Files) != 1 || got.Files[0].Ref == f.Ref {
		t.Fatalf("not named anew: %s", m.Data)
	}
	if q, err := b.s.files.Lookup(ch, got.Files[0].Ref); err != nil || !strings.HasSuffix(q, "pic.png") {
		t.Fatalf("lookup: %q %v", q, err)
	}
	for _, u := range upgrades {
		if b.s.st.Kept(upgradePrefix+u.name) == "" {
			t.Fatalf("%s not marked done", u.name)
		}
	}
	// Done: not again, whatever is there now.
	d2, _ := json.Marshal(channel.Data{Files: []api.FileRef{f}})
	seq2, _, _ := b.s.st.AddChannelMessage(store.ChannelMessage{Channel: ch, Kind: channel.KindUser, Text: "again", Data: string(d2)})
	b.s.upgrade()
	m2, _, _ := b.s.st.ChannelMessage(ch, seq2)
	if m2.Data != string(d2) {
		t.Fatalf("run again: %s", m2.Data)
	}
}

// An Iridium paired before v0.2.101 has what it shares noted once: its approved logins that are
// no person of its and no seat; one noted already is left as it is.
func TestUpgradeShares(t *testing.T) {
	t.Parallel()
	b := start(t)
	old, _, err := b.s.gate().CreateApp("old", linkAppType)
	if err != nil {
		t.Fatal(err)
	}
	noted, _, err := b.s.gate().CreateApp("noted", linkAppType)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, id := range []string{"claude", "u:1", "local", "seat~1"} {
		if _, err := b.s.st.AddApprovedLogin(old.ID, id, id, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.s.st.AddLogin(old.ID, "codex", "codex", 10, now); err != nil {
		t.Fatal(err)
	}
	b.s.st.AddApprovedLogin(noted.ID, "claude", "claude", now)
	b.s.st.Keep(sharesKey(noted.ID), `["pi"]`)
	b.s.st.Keep(upgradePrefix+"0.2.109-shares", "")
	b.s.upgrade()
	if got := b.s.sharesOf(old.ID); len(got) != 1 || got[0] != "claude" {
		t.Fatalf("old: %v", got)
	}
	if got := b.s.sharesOf(noted.ID); len(got) != 1 || got[0] != "pi" {
		t.Fatalf("noted: %v", got)
	}
}

// A usage row from before the rows said where they ran is placed once: where its session is (one
// this Iridium does not host: here).
func TestUpgradeUsageMachine(t *testing.T) {
	t.Parallel()
	s, cfg, _ := setup(t)
	if err := s.st.AddUsage(store.Usage{Terminal: "x", Session: "gone", Agent: "claude", Model: "m", Input: 5}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsage(store.Usage{Terminal: "x", Session: "far", Machine: "m1", Agent: "claude", Model: "m", Input: 7}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.StateDir, "iridium.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE usage SET machine = NULL WHERE session = 'gone'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, u := range upgrades {
		_ = s.st.Keep(upgradePrefix+u.name, "")
	}
	s.upgrade()
	if ids, err := s.st.UsageSessionsUnplaced(); err != nil || len(ids) != 0 {
		t.Fatalf("unplaced: %v %v", ids, err)
	}
	here, err := s.st.UsageBy(0, func(time.Time) string { return "d" }, nil, store.UsageOf{Keep: func(m string) bool { return m == "" }})
	if err != nil || len(here) != 1 || here[0].Input != 5 {
		t.Fatalf("here: %+v %v", here, err)
	}
}

// The use of a session run for another Iridium, counted to "link" before 0.2.110, is that
// Iridium's: the one its session is run for, else the one linked here alone.
func TestUpgradeUsageLink(t *testing.T) {
	t.Parallel()
	s, _, _ := setup(t)
	if _, err := s.links.Add(serverlink.Link{ID: "l1", Name: "Bee", URL: "https://bee.example", App: "appB"}); err != nil {
		t.Fatal(err)
	}
	s.st.Keep(session.DrivenKey+"run", "appX/run")
	for _, u := range []store.Usage{
		{Terminal: oldLinkUsage, Session: "run", Agent: "claude", Model: "m", Input: 1},
		{Terminal: oldLinkUsage, Session: "done", Agent: "claude", Model: "m", Input: 2},
		{Terminal: "kumo", Session: "own", Agent: "claude", Model: "m", Input: 4},
	} {
		if err := s.st.AddUsage(u); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range upgrades {
		_ = s.st.Keep(upgradePrefix+u.name, "")
	}
	s.upgrade()
	got, err := s.st.UsageBy(0, func(time.Time) string { return "d" }, nil, store.UsageOf{})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]int64{}
	for _, r := range got {
		if r.Via != "" {
			t.Fatalf("by an app: %+v", r)
		}
		by[r.Terminal] += r.Input
	}
	if by["appX"] != 1 || by["appB"] != 2 || by["kumo"] != 4 || by[oldLinkUsage] != 0 {
		t.Fatalf("counted to: %v", by)
	}
}
