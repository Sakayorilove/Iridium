package store

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// NoOwn (0.2.110) on rows written by hand, one of each kind: an old own channel's rows deleted
// and the columns naming it cleared; a log with a person's words moved to a channel; the scripts
// put on the channel the session was moved to, or dropped; a channel of a session with no row
// archived, not one at a computer away; a card promoted; ids of no session left; the schema
// dropped; and a second run does nothing.
func TestNoOwn(t *testing.T) {
	s, path := open(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := s.db.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	say := func(ch, author, kind, text, saidIn string) int64 {
		t.Helper()
		seq, _, err := s.AddChannelMessage(ChannelMessage{Channel: ch, Author: author, Kind: kind, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if saidIn != "" {
			exec(`UPDATE channel_messages SET said_in = ? WHERE channel = ? AND seq = ?`, saidIn, ch, seq)
		}
		return seq
	}
	channel := func(id, machine string) {
		exec(`INSERT INTO channels (id, name, machine, created_at) VALUES (?, ?, ?, 1)`, id, "room "+id, machine)
	}
	member := func(ch, m string) {
		exec(`INSERT INTO channel_members (channel, member, triggers, joined_at) VALUES (?, ?, '[]', 1)`, ch, m)
	}
	keep := func(k, v string) { exec(`INSERT INTO meta (key, value) VALUES (?, ?)`, k, v) }
	known := map[string]bool{"s1": true, "s3": true}
	rowed := map[string]bool{"s1": true, "s3": true}
	d := OwnDefaults{Everyone: "*", PersonRow: "all", AgentOn: "[]"}
	n := 0
	newID := func() string { n++; return "n" + string(rune('0'+n)) }
	run := func() (*NoOwnReport, error) {
		return s.NoOwn(d, newID, func(id string) bool { return known[id] }, func(id string) bool { return rowed[id] },
			func(id string) OwnInfo { return OwnInfo{Name: "title of " + id} })
	}

	// s1: a session moved by MoveOwn to c1, its own channel's rows left behind.
	channel("c1", "")
	member("c1", "*")
	member("c1", "agent:s1")
	keep("own:s1", "c1")
	say("c1", "ir_web/k", "user", "hello in c1", "")
	say("c1", "agent:s1", "said", "hi in c1", "")
	member("s1", "*")
	member("s1", "agent:s1")
	at := say("s1", "agent:s1", "said", "hi copied", "c1")
	say("s1", "agent:s1", "ask", "may I?", "")
	exec(`INSERT INTO channel_reads (channel, reader, seq, at) VALUES ('s1', 'ir_web/k', ?, 1), ('c1', 'ir_web/k', 2, 1)`, at)
	exec(`INSERT INTO channel_ats (channel, reader, seq) VALUES ('s1', 'ir_web/k', ?)`, at)
	exec(`INSERT INTO channel_reactions (channel, seq, emoji, member, at) VALUES ('s1', ?, '👍', 'ir_web/k', 1)`, at)
	exec(`INSERT INTO channel_recalls (channel, seq, at) VALUES ('s1', ?, 1)`, at)
	exec(`INSERT INTO calls (session, channel, open) VALUES ('s1', 's1', 1), ('s1', 'c1', 0)`)
	exec(`INSERT INTO usage (at, terminal, session, agent, model, input, output, cache_read, cache_write, channel) VALUES
		(1, '', 's1', 'claude', 'm', 1, 1, 0, 0, 's1'), (2, '', 's1', 'claude', 'm', 1, 1, 0, 0, 'c1'), (3, '', 'x', 'claude', 'm', 1, 1, 0, 0, 'gone')`)
	exec(`INSERT INTO injections (session, channel, at, record) VALUES ('s1', 's1', 1, '{}'), ('s1', 'c1', 1, '{}')`)
	exec(`INSERT INTO memories (owner, text, session, channel, at) VALUES ('c:s1', 'remember', 's1', 's1', 1)`)
	exec(`INSERT INTO profile_told (session, channel, told) VALUES ('s1', 's1', 'x'), ('s1', 'c1', 'y')`)
	exec(`INSERT INTO channel_scripts (channel, name, run, created_at, changed_at) VALUES ('s1', 'greet', 'echo', 1, 1)`)
	exec(`INSERT INTO script_runs (channel, name, at) VALUES ('s1', 'greet', 1)`)
	keep("archived:s1/ir_web/k", "1")
	keep("archived:c1/ir_web/k", "1")
	exec(`INSERT INTO favorites (member, channel, sort) VALUES ('ir_web/k', 's1', 1)`)
	exec(`INSERT INTO profiles (key, intro, at) VALUES ('g:c1', 'the room', 1), ('g:s1', 'set since', 1), ('c:s1', 'the agent', 1)`)
	exec(`INSERT INTO avatars (key, image, version, at) VALUES ('b:g:c1', x'00', 'v', 1)`)

	// s2: no longer on disk, its own channel by its agent's words; moved to c2, which has a
	// card and a script of the name of its own already. No row: c2 archived.
	channel("c2", "")
	keep("own:s2", "c2")
	say("s2", "agent:s2", "said", "old words", "c2")
	exec(`INSERT INTO channel_scripts (channel, name, run, created_at, changed_at) VALUES ('s2', 'x', 'a', 1, 1), ('c2', 'x', 'b', 1, 1)`)
	exec(`INSERT INTO profiles (key, intro, at) VALUES ('g:c2', 'old', 1), ('c:c2', 'new', 1)`)

	// s3: a person's words still in its own channel: moved to a channel of its own.
	member("s3", "*")
	member("s3", "agent:s3")
	say("s3", "ir_web/k", "user", "anyone there", "")
	say("s3", "agent:s3", "said", "yes", "")
	say("s3", "terminal", "user", "typed", "")

	// s4: at a computer away, not known now: its channel stays shown.
	channel("c4", "mac")
	keep("own:s4", "c4")

	// gone: a channel removed (its row and members), what was said in it stays: no session's.
	say("gone", "ir_web/k", "user", "kept", "")

	if _, err := run(); !errors.Is(err, ErrOwnFirst) {
		t.Fatalf("before MoveOwn: %v", err)
	}
	keep(ownDone, "1")
	rep, err := run()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", rep.Text())
	if _, err := os.Stat(path + ".v0.2.110.bak"); err != nil || rep.Backup != path+".v0.2.110.bak" {
		t.Errorf("no copy: %v %q", err, rep.Backup)
	}
	if rep.IDs != 3 || !slices.Equal(rep.Left, []string{"gone"}) {
		t.Errorf("ids %d, left %v", rep.IDs, rep.Left)
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		for _, tb := range noOwnTables {
			if c := count(`SELECT COUNT(*) FROM `+tb+` WHERE channel = ?`, id); c != 0 {
				t.Errorf("%s: %d rows of %s left", tb, c, id)
			}
		}
	}
	if c := count(`SELECT COUNT(*) FROM channel_messages WHERE channel = 'gone'`); c != 1 {
		t.Errorf("gone's messages: %d", c)
	}
	if c := count(`SELECT COUNT(*) FROM channel_fts WHERE rowid NOT IN (SELECT rowid FROM channel_messages)`); c != 0 {
		t.Errorf("%d rows of the index of no message", c)
	}
	if got, err := s.SearchChannelMessages("c1", "hello", 10); err != nil || len(got) != 1 {
		t.Errorf("c1 searched after the column dropped: %v %v", got, err)
	}
	for q, want := range map[string]int{
		`SELECT COUNT(*) FROM usage WHERE channel = ''`:                                                 1,
		`SELECT COUNT(*) FROM usage WHERE channel IN ('c1', 'gone')`:                                    2,
		`SELECT COUNT(*) FROM injections WHERE channel = ''`:                                            1,
		`SELECT COUNT(*) FROM memories WHERE channel = ''`:                                              1,
		`SELECT COUNT(*) FROM profile_told`:                                                             1,
		`SELECT COUNT(*) FROM calls`:                                                                    1,
		`SELECT COUNT(*) FROM channel_reads`:                                                            1,
		`SELECT COUNT(*) FROM meta WHERE key LIKE 'own:%'`:                                              0,
		`SELECT COUNT(*) FROM meta WHERE key = 'archived:c1/ir_web/k'`:                                  1,
		`SELECT COUNT(*) FROM meta WHERE key = 'archived:s1/ir_web/k'`:                                  0,
		`SELECT COUNT(*) FROM favorites WHERE channel = 's1'`:                                           1,
		`SELECT COUNT(*) FROM channel_scripts WHERE channel = 'c1'`:                                     1,
		`SELECT COUNT(*) FROM script_runs WHERE channel = 'c1'`:                                         1,
		`SELECT COUNT(*) FROM channel_scripts WHERE channel = 'c2'`:                                     1,
		`SELECT COUNT(*) FROM channel_scripts WHERE run = 'a'`:                                          0,
		`SELECT COUNT(*) FROM profiles WHERE key = 'c:c1' AND intro = 'the room'`:                       1,
		`SELECT COUNT(*) FROM avatars WHERE key = 'b:c:c1'`:                                             1,
		`SELECT COUNT(*) FROM profiles WHERE key = 'c:c2' AND intro = 'new'`:                            1,
		`SELECT COUNT(*) FROM profiles WHERE key = 'c:s1'`:                                              1,
		`SELECT COUNT(*) FROM profiles WHERE key LIKE 'g:%' OR key LIKE 'b:g:%'`:                        0,
		`SELECT COUNT(*) FROM avatars WHERE key LIKE 'g:%' OR key LIKE 'b:g:%'`:                         0,
		`SELECT COUNT(*) FROM shown WHERE agent = '' AND session = 'c2' AND shown = 0`:                  1,
		`SELECT COUNT(*) FROM shown WHERE session = 'c4'`:                                               0,
		`SELECT COUNT(*) FROM shown WHERE session = 'c1'`:                                               0,
		`SELECT COUNT(*) FROM pragma_table_info('channel_messages') WHERE name = 'said_in'`:             0,
		`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('channel_sync', 'channel_messages_said_in')`: 0,
	} {
		if got := count(q); got != want {
			t.Errorf("%s: %d, want %d", q, got, want)
		}
	}
	if rep.Named["favorites.channel"] != 1 || len(rep.Hidden) != 1 || !strings.HasPrefix(rep.Hidden[0], "c2 ") {
		t.Errorf("named %v, hidden %v", rep.Named, rep.Hidden)
	}
	if !slices.Equal(rep.Scripts, []string{"s1/greet: on channel c1", "s2/x: dropped"}) {
		t.Errorf("scripts %v", rep.Scripts)
	}
	if len(rep.Promoted) != 2 {
		t.Errorf("promoted %v", rep.Promoted)
	}
	// s3's log in a channel of its own: the person's words, its agent's and the terminal's, in
	// order; s3 its member.
	if len(rep.Moved) != 1 || rep.Moved[0].Session != "s3" {
		t.Fatalf("moved %+v", rep.Moved)
	}
	ch := rep.Moved[0].Channel
	var name string
	if err := s.db.QueryRow(`SELECT name FROM channels WHERE id = ?`, ch).Scan(&name); err != nil || name != "title of s3" {
		t.Errorf("channel %s: %q %v", ch, name, err)
	}
	var texts []string
	rows, err := s.db.Query(`SELECT text FROM channel_messages WHERE channel = ? ORDER BY seq`, ch)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var x string
		rows.Scan(&x)
		texts = append(texts, x)
	}
	rows.Close()
	if !slices.Equal(texts, []string{"anyone there", "yes", "typed"}) {
		t.Errorf("%s: %v", ch, texts)
	}
	if count(`SELECT COUNT(*) FROM channel_members WHERE channel = ? AND member = 'agent:s3'`, ch) != 1 {
		t.Errorf("s3 no member of %s", ch)
	}

	// Again: nothing.
	tx, _ := s.db.Begin()
	before, _ := tableRows(tx)
	tx.Rollback()
	if rep, err := run(); rep != nil || err != nil {
		t.Errorf("again: %+v %v", rep, err)
	}
	tx, _ = s.db.Begin()
	after, _ := tableRows(tx)
	tx.Rollback()
	for k, v := range before {
		if after[k] != v {
			t.Errorf("again: %s %d → %d", k, v, after[k])
		}
	}
}

// On a new database: the schema dropped, no copy, no report.
func TestNoOwnNew(t *testing.T) {
	s, path := open(t)
	if err := s.Keep(ownDone, "1"); err != nil {
		t.Fatal(err)
	}
	if rep, err := s.NoOwn(OwnDefaults{}, nil, nil, nil, nil); rep != nil || err != nil {
		t.Fatalf("%+v %v", rep, err)
	}
	if _, err := os.Stat(path + ".v0.2.110.bak"); err == nil {
		t.Error("a copy of a new database")
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('channel_messages') WHERE name = 'said_in'`).Scan(&n)
	if n != 0 {
		t.Error("said_in kept")
	}
}
