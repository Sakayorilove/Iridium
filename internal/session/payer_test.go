package session

import (
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
)

func TestPayer(t *testing.T) {
	m := &Manager{o: Options{Owner: func(id string) (string, string) {
		switch id {
		case "s1":
			return "kumo", ""
		case "s3": // kumo's ir at the computer pc
			return "kumo", "pc"
		case "s4": // a login of the app bot
			return "bot/u1", "bot"
		}
		return "", ""
	}}}
	for _, c := range []struct{ id, from, want, via string }{
		{"s1", "alice", "alice", ""},          // a person's own message: theirs
		{"s1", api.HostID, "kumo", ""},        // a channel's relay: the person it is for
		{"s1", api.SourceIridium, "kumo", ""}, // Iridium's own prompt
		{"s1", "", "kumo", ""},                // no one known
		{"s2", api.HostID, api.HostID, ""},    // no person known: as it was
		{"s3", api.HostID, "kumo", "pc"},      // a relay for one who spoke by a computer
		{"s3", "kumo", "kumo", "pc"},          // their own message, by it
		{"s3", "alice", "alice", ""},          // another's message: theirs alone
		{"s4", "bot", "bot/u1", "bot"},        // an app's message: its login's, by it
	} {
		if got, via := m.payer(c.id, c.from); got != c.want || via != c.via {
			t.Errorf("payer(%q, %q) = %q, %q, want %q, %q", c.id, c.from, got, via, c.want, c.via)
		}
	}
	if got, _ := (&Manager{}).payer("s1", api.HostID); got != api.HostID {
		t.Errorf("no Owner: %q", got)
	}
}
