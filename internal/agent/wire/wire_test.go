package wire

import (
	"reflect"
	"testing"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
)

func TestEventsRoundTrip(t *testing.T) {
	cost := 0.5
	for _, e := range []agent.Event{
		agent.TurnStart{Input: "hi"},
		agent.TextDelta{Text: "a\nb"},
		agent.ToolStart{ID: "1", Name: "Bash", Input: map[string]any{"command": "ls"}, ParentID: "0"},
		agent.AskOpen{Ask: api.Ask{RequestID: "r"}},
		agent.TurnUsage{Tokens: agent.Tokens{}, Context: 9, CostUSD: &cost},
		agent.TurnEnd{Reply: "done"},
	} {
		b, err := Event(e)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range b {
			if c == '\n' {
				t.Fatalf("%T: a newline in its line", e)
			}
		}
		got, err := ReadEvent(b)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, e) {
			t.Errorf("%T: got %+v, want %+v", e, got, e)
		}
	}
	if _, err := ReadEvent([]byte(`{"t":"Nope","e":{}}`)); err == nil {
		t.Error("an unknown event was read")
	}
}

func TestCommandRoundTrip(t *testing.T) {
	b, err := Command{Send: &Send{ID: "x", Human: true}}.Line()
	if err != nil {
		t.Fatal(err)
	}
	c, err := ReadCommand(b)
	if err != nil || c.Send == nil || c.Send.ID != "x" || !c.Send.Human {
		t.Fatalf("got %+v, %v", c, err)
	}
}
