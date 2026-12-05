package store

import "testing"

// FindMessages: one query over every channel asked for, the latest first, paged by Key; every
// kind of message but a note, none gone, a message found by its words as they are now.
func TestFindMessages(t *testing.T) {
	s, _ := open(t)
	add := func(ch, kind, text string) int64 {
		seq, _, err := s.AddChannelMessage(ChannelMessage{Channel: ch, Author: "agent:s1", Kind: kind, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	add("a", "user", "deploy the passkey gate")
	add("a", "said", "looking at the passkey store first") // an agent's words as it went
	add("b", "error", "passkey: 余额不足")
	add("b", "note", "passkey joined") // Iridium's own line: not found
	gone := add("c", "said", "passkey copy")
	if err := s.DropChannelMessage("c", gone); err != nil {
		t.Fatal(err)
	}
	work := add("c", "work", "")
	if err := s.SetChannelMessageKind("c", work, "said"); err != nil {
		t.Fatal(err)
	}
	if err := s.EditChannelMessage("c", work, "the passkey works now"); err != nil {
		t.Fatal(err)
	}
	texts := func(fs []Found) (out []string) {
		for _, f := range fs {
			out = append(out, f.Channel+":"+f.Text)
		}
		return out
	}
	all, err := s.FindMessages(nil, "passkey", 0, 10)
	if got := texts(all); err != nil || len(got) != 4 || got[0] != "c:the passkey works now" || got[1] != "b:passkey: 余额不足" || got[3] != "a:deploy the passkey gate" {
		t.Fatalf("every channel: %q %v", got, err)
	}
	page, _ := s.FindMessages(nil, "passkey", 0, 2)
	next, _ := s.FindMessages(nil, "passkey", page[1].Key, 2)
	if got := texts(append(page, next...)); len(got) != 4 || got[2] != all[2].Channel+":"+all[2].Text {
		t.Errorf("paged: %q", got)
	}
	if end, _ := s.FindMessages(nil, "passkey", next[1].Key, 2); len(end) != 0 {
		t.Errorf("past the last: %q", texts(end))
	}
	if got, _ := s.FindMessages([]string{"a"}, "pass", 0, 10); len(got) != 2 {
		t.Errorf("of a, the last word a prefix: %q", texts(got))
	}
	if got, _ := s.FindMessages([]string{"b"}, "余额", 0, 10); len(got) != 1 {
		t.Errorf("CJK: %q", texts(got))
	}
	if got, _ := s.FindMessages([]string{}, "passkey", 0, 10); len(got) != 0 {
		t.Errorf("of no channel: %q", texts(got))
	}
	if got, _ := s.FindMessages(nil, "  ", 0, 10); len(got) != 0 {
		t.Errorf("no words: %q", texts(got))
	}
}
