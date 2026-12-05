package store

import (
	"path/filepath"
	"slices"
	"testing"
)

// Calls are kept: added open, changed, closed (read by their turn still), dropped; a new store
// reads the open ones back.
func TestCalls(t *testing.T) {
	s, path := open(t)
	a, err := s.AddCall(Call{Session: "s1", Input: "in1", Channel: "c1", Seq: 3, Line: 10, Open: true})
	must(t, err)
	b, err := s.AddCall(Call{Session: "s1", Channel: "c2", Seq: 7, Open: true})
	must(t, err)
	gone, err := s.AddCall(Call{Session: "s2", Channel: "c1", Seq: 4, Open: true})
	must(t, err)
	must(t, s.DropCall(gone))
	must(t, s.SetCall(Call{ID: a, Session: "s1", Turn: "t1", Line: 20, Spoke: true, Held: true, Tasks: []string{"bg"}, Open: true}))
	must(t, s.SetCall(Call{ID: b, Session: "s1", Turn: "t1", Open: false}))
	s.Close()
	s = reopen(t, path)
	defer s.Close()
	open, err := s.OpenCalls()
	must(t, err)
	if len(open) != 1 || open[0].ID != a || open[0].Turn != "t1" || open[0].Input != "in1" || open[0].Channel != "c1" ||
		open[0].Seq != 3 || open[0].Line != 20 || !open[0].Spoke || !open[0].Held || !slices.Equal(open[0].Tasks, []string{"bg"}) || !open[0].Open {
		t.Fatalf("open: %+v", open)
	}
	turn, err := s.TurnCalls("s1", "t1")
	must(t, err)
	if len(turn) != 2 || turn[0].ID != a || turn[1].ID != b || turn[1].Open || turn[1].Channel != "c2" {
		t.Fatalf("the turn's: %+v", turn)
	}
	if none, _ := s.TurnCalls("s1", ""); len(none) != 0 {
		t.Fatalf("of no turn: %+v", none)
	}
}

// Closed calls beyond the latest callsKept of a session go as another closes.
func TestCallsKept(t *testing.T) {
	s, _ := open(t)
	for i := range callsKept + 5 {
		id, err := s.AddCall(Call{Session: "s1", Turn: "t", Channel: "c", Seq: int64(i), Open: true})
		must(t, err)
		must(t, s.SetCall(Call{ID: id, Session: "s1", Turn: "t"}))
	}
	cs, err := s.TurnCalls("s1", "t")
	must(t, err)
	if len(cs) != callsKept || cs[0].Seq != 5 {
		t.Fatalf("kept %d, the first %+v", len(cs), cs[0])
	}
}

// Migration 65: the calls kept in meta ("calls:<session>", a JSON list) are rows, open, of no
// turn; the meta keys go.
func TestMigrateCallsOfMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "iridium.db")
	db := openAt(t, path, 64)
	if _, err := db.Exec(`INSERT INTO meta (key, value) VALUES
		('calls:s1', '[{"channel":"c1","seq":2,"from":5,"input":"in1","spoke":true},{"channel":"c2","seq":9,"held":true,"tasks":["bg"]}]'),
		('calls:s2', '[{"seq":1}]'),
		('calls:s3', 'not json'),
		('other', 'kept')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	must(t, err)
	defer s.Close()
	cs, err := s.OpenCalls()
	must(t, err)
	if len(cs) != 2 {
		t.Fatalf("calls: %+v", cs)
	}
	if c := cs[0]; c.Session != "s1" || c.Channel != "c1" || c.Seq != 2 || c.Line != 5 || c.Input != "in1" || !c.Spoke || c.Turn != "" || !c.Open {
		t.Errorf("the first: %+v", c)
	}
	if c := cs[1]; c.Channel != "c2" || !c.Held || !slices.Equal(c.Tasks, []string{"bg"}) {
		t.Errorf("the held one: %+v", c)
	}
	var n int
	must(t, s.db.QueryRow(`SELECT COUNT(*) FROM meta WHERE key LIKE 'calls:%'`).Scan(&n))
	if n != 0 {
		t.Errorf("%d meta keys of calls left", n)
	}
	var v string
	if s.db.QueryRow(`SELECT value FROM meta WHERE key = 'other'`).Scan(&v); v != "kept" {
		t.Errorf("another meta key: %q", v)
	}
}
