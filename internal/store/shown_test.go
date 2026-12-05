package store

import (
	"path/filepath"
	"testing"
)

func TestShown(t *testing.T) {
	s, _ := open(t)
	if _, ok, err := s.ShownRow("claude", "a"); ok || err != nil {
		t.Fatalf("a marker of nothing: %v %v", ok, err)
	}
	if c, err := s.Show("claude", "a"); !c || err != nil {
		t.Fatalf("show: %v %v", c, err)
	}
	if c, _ := s.Show("claude", "a"); c {
		t.Fatal("shown twice changed it")
	}
	must(t, s.Hide("claude", "a", 120, 7))
	r, ok, _ := s.ShownRow("claude", "a")
	if !ok || r.Shown || r.Size != 120 || r.QuietUntil != 7 {
		t.Fatalf("hidden: %+v", r)
	}
	if c, _ := s.Show("claude", "a"); !c {
		t.Fatal("shown again did not change it")
	}
	// Another agent's session of the same id is another marker.
	if v, _ := s.Visibility(); !v.Shown("claude", "a") || v.Shown("codex", "a") {
		t.Fatalf("visibility: %+v", v)
	}
	a, err := s.WatchingSince()
	b, _ := s.WatchingSince()
	if err != nil || a == 0 || a != b {
		t.Fatalf("watching since %d then %d: %v", a, b, err)
	}
}

// What the old archive flag hid (4) and no look found since goes (62); a channel's marker, of
// no agent too, stays.
func TestShownFromArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "iridium.db")
	db := openAt(t, path, 61)
	// 'old' as 4 made it of the archive flag.
	if _, err := db.Exec(`INSERT INTO shown (agent, session, shown, size, quiet_until, at) VALUES
		('', 'old', 0, -1, 0, 1), ('', 'chan', 1, 0, 0, 1), ('', 'chan-gone', 0, 0, 0, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, _ := s.Visibility()
	if _, ok := v.Row("", "old"); ok || len(v) != 2 || !v.Shown("", "chan") || v.Shown("", "chan-gone") {
		t.Fatalf("markers: %+v", v)
	}
	if _, ok, _ := s.ShownRow("pi", "old"); ok {
		t.Fatal("the old one under an agent")
	}
}
