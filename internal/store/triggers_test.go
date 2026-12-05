package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// 63: Web Push's tables, the public links and the members' send are gone; 64: every agent's
// subscriptions a list of them, with the events named as now, the scripts' and the archived
// agents' too.
func TestMigrateTriggersNow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "iridium.db")
	db := openAt(t, path, 61)
	for _, q := range []string{
		`INSERT INTO channel_members (channel, member, triggers, send, seen, joined_at) VALUES
			('c', '*', 'all', '', 0, 1),
			('c', 'agent:old', '["*","agent:x"]', 'ir', 0, 2),
			('c', 'agent:at', 'at', 'ir', 0, 3),
			('c', 'agent:none', '', 'ir', 0, 4),
			('c', 'agent:events', '[{"event":["recv","people","script","on","join"],"text":"hi"},{"command":"go"}]', 'direct', 0, 5),
			('c', 'agent:now', '[{"event":["wake"]}]', 'ir', 0, 6)`,
		`INSERT INTO channel_scripts (channel, name, run, triggers, enabled, made, changed, created_at, changed_at) VALUES
			('c', 'greet', 'echo hi', '[{"event":["people"]},{"cron":"0 9 * * *"}]', 1, '{}', '{}', 1, 1)`,
		`INSERT INTO meta (key, value) VALUES ('archived:c/agent:gone', '{"at":1,"nick":"gone","on":[{"event":["recv"]}]}'),
			('archived:c/agent:back', '')`,
		`INSERT INTO public_links (session, hash, created_at) VALUES ('s', 'h', 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ms, err := s.ChannelMembers("c")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range ms {
		got[m.Member] = m.Triggers
	}
	for member, want := range map[string]string{
		"*":            "all",
		"agent:old":    `[{"message":{"from":["*","agent:x"]}}]`,
		"agent:at":     "[]",
		"agent:none":   "[]",
		"agent:events": `[{"event":["wake","join"],"text":"hi"},{"command":"go"}]`,
		"agent:now":    `[{"event":["wake"]}]`,
	} {
		if got[member] != want {
			t.Errorf("%s: %s, not %s", member, got[member], want)
		}
	}
	if x, _, err := s.Script("c", "greet"); err != nil || x.Triggers != `[{"event":["join"]},{"cron":"0 9 * * *"}]` {
		t.Errorf("script: %+v %v", x, err)
	}
	var a struct {
		Nick string
		On   json.RawMessage
	}
	if json.Unmarshal([]byte(s.Kept("archived:c/agent:gone")), &a) != nil || a.Nick != "gone" || string(a.On) != `[{"event":["wake"]}]` {
		t.Errorf("archived: %s", s.Kept("archived:c/agent:gone"))
	}
	var n int
	if s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('push_subscriptions', 'push_rules', 'public_links')`).Scan(&n); n != 0 {
		t.Errorf("%d dead tables left", n)
	}
	if s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('channel_members') WHERE name = 'send'`).Scan(&n); n != 0 {
		t.Error("send left")
	}
}
