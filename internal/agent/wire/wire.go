// Package wire is an agent's events and what it is told, a line each: how an Iridium that
// drives an agent gives it to the Iridium whose channel it is a member of (docs/link.md
// "无转发"). A line is one JSON object, never holding a newline.
package wire

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
)

// kinds are the events carried, by their type's name.
var kinds = map[string]reflect.Type{}

func init() {
	for _, e := range []agent.Event{
		agent.TurnStart{}, agent.TurnEnd{}, agent.TurnFailed{}, agent.StateChange{}, agent.TextDelta{},
		agent.MessageDone{}, agent.ToolDraft{}, agent.ToolDraftDelta{}, agent.ToolStart{}, agent.ToolDone{},
		agent.AskOpen{}, agent.AskCancel{}, agent.PendingAsks{}, agent.Tasks{}, agent.Taken{}, agent.Started{},
		agent.Cleared{}, agent.Hello{}, agent.TurnUsage{}, agent.QuotaHit{}, agent.Compacted{},
		agent.ProtocolError{}, agent.Record{}, agent.RecordLines{}, agent.Offered{}, agent.GiveUp{},
	} {
		t := reflect.TypeOf(e)
		kinds[t.Name()] = t
	}
}

type line struct {
	T string          `json:"t"`
	E json.RawMessage `json:"e"`
}

// Event is e as a line (no newline at its end).
func Event(e agent.Event) ([]byte, error) {
	t := reflect.TypeOf(e)
	if _, ok := kinds[t.Name()]; !ok {
		return nil, fmt.Errorf("wire: no event %s", t.Name())
	}
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	return json.Marshal(line{T: t.Name(), E: b})
}

// ReadEvent is the event a line of Event's is.
func ReadEvent(b []byte) (agent.Event, error) {
	var l line
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	t, ok := kinds[l.T]
	if !ok {
		return nil, fmt.Errorf("wire: no event %q", l.T)
	}
	v := reflect.New(t)
	if err := json.Unmarshal(l.E, v.Interface()); err != nil {
		return nil, err
	}
	return v.Elem().Interface().(agent.Event), nil
}

// Command is what the agent is told: one of its fields set.
type Command struct {
	Send      *Send       `json:"send,omitempty"`
	Interrupt bool        `json:"interrupt,omitempty"`
	Answer    *api.Answer `json:"answer,omitempty"`
	// Model, Effort: what is set for it at the channel's Iridium ("" the agent's own).
	Model  *string `json:"model,omitempty"`
	Effort *string `json:"effort,omitempty"`
}

// Send is a message to the agent (agent.Message; its pictures as they are). Text: the words as
// the channel's Iridium assembled them, whole; given there as they are (assemble.Input).
type Send struct {
	ID     string        `json:"id,omitempty"`
	Text   string        `json:"text"`
	Human  bool          `json:"human,omitempty"`
	Images []agent.Image `json:"images,omitempty"`
}

// Line is c as a line.
func (c Command) Line() ([]byte, error) { return json.Marshal(c) }

// ReadCommand is the command a line of Command.Line's is.
func ReadCommand(b []byte) (Command, error) {
	var c Command
	err := json.Unmarshal(b, &c)
	return c, err
}
