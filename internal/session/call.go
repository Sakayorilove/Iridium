package session

import "encoding/json"

// Call is what woke a session's turn, given with what is sent to it (Manager.SendAs,
// sessions.Sessions.SendAs): the Iridium the call came from (Ir: "" this one; on the Iridium that
// runs the session for another, that link's ID), the channel there and its message's number, and
// where the words come from (From, session.From's tag). The agent is told none of it but the
// labels on its input; Iridium keeps it (docs/route.md).
type Call struct {
	Ir      string `json:"ir,omitempty"`
	Channel string `json:"channel,omitempty"`
	Seq     int64  `json:"seq,omitempty"`
	From    string `json:"from,omitempty"`
}

// FromTag is a Call of no channel: words from from alone.
func FromTag(from string) Call { return Call{From: from} }

// UnmarshalJSON takes a Call, or a bare string as an Iridium before 0.2.110 sends in its place
// (SendAs' from): that string is its From.
func (c *Call) UnmarshalJSON(b []byte) error {
	var from string
	if json.Unmarshal(b, &from) == nil {
		*c = Call{From: from}
		return nil
	}
	type plain Call
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*c = Call(p)
	return nil
}
