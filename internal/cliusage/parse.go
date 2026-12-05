package cliusage

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
)

// tokens are the four kinds a usage row has: input not from the cache, output, read from the cache,
// written to it.
type tokens struct {
	In  int64 `json:"in,omitempty"`
	Out int64 `json:"out,omitempty"`
	CR  int64 `json:"cr,omitempty"`
	CW  int64 `json:"cw,omitempty"`
}

func (t tokens) zero() bool { return t == tokens{} }

func (t tokens) add(u tokens) tokens {
	return tokens{t.In + u.In, t.Out + u.Out, t.CR + u.CR, t.CW + u.CW}
}

// over is what t has more than base, kind by kind (none less: a total that went back is not taken
// from).
func (t tokens) over(base tokens) tokens {
	d := func(a, b int64) int64 { return max(a-b, 0) }
	return tokens{d(t.In, base.In), d(t.Out, base.Out), d(t.CR, base.CR), d(t.CW, base.CW)}
}

// state is where the reading of one transcript stands, kept with its cursor (store.CLICursor.Last).
type state struct {
	// Turn: when the turn being read began (ms): the prompt that began it; 0 none seen yet.
	Turn int64 `json:"turn,omitempty"`
	// Open: Codex: a turn begun and none of its usage read yet (its user_message is not another).
	Open bool `json:"open,omitempty"`
	// ID, Seen: Claude: the last message read and its usage counted (its lines repeat it, growing);
	// Codex: Seen is the session's last total.
	ID    string `json:"id,omitempty"`
	Seen  tokens `json:"seen,omitempty"`
	Model string `json:"model,omitempty"` // Codex: the model its turn_context said
}

// piece is usage one line adds: to the turn begun at turn (ms), of model, written at at (ms).
type piece struct {
	turn, at int64
	model    string
	t        tokens
	cost     *float64 // what the agent said it cost (pi's); nil: priced by the model, as hosted rows are
}

// line reads one line of agent's transcript into st: the usage it adds, if any.
func line(agent api.Agent, st *state, b []byte) (piece, bool) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return piece{}, false
	}
	switch agent {
	case api.AgentClaude:
		return claudeLine(st, b)
	case api.AgentCodex:
		return codexLine(st, b)
	case api.AgentPi:
		return piLine(st, b)
	}
	return piece{}, false
}

func ms(ts string) int64 {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// Claude Code: ~/.claude/projects/<folder>/<id>.jsonl. A prompt is a user line that is not a tool's
// result (nor Claude's own, isMeta); an assistant line carries its message's usage, the same
// message's lines repeating it as it grows.
func claudeLine(st *state, b []byte) (piece, bool) {
	var l struct {
		Type        string `json:"type"`
		Timestamp   string `json:"timestamp"`
		IsMeta      bool   `json:"isMeta"`
		IsSidechain bool   `json:"isSidechain"`
		Message     *struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Content json.RawMessage `json:"content"`
			Usage   *struct {
				Input      int64 `json:"input_tokens"`
				Output     int64 `json:"output_tokens"`
				CacheRead  int64 `json:"cache_read_input_tokens"`
				CacheWrite int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil || l.Message == nil {
		return piece{}, false
	}
	at := ms(l.Timestamp)
	switch l.Type {
	case "user":
		// A subagent's lines are all a sidechain's: its task, the first, begins its one turn.
		if !l.IsMeta && prompt(l.Message.Content) && (!l.IsSidechain || st.Turn == 0) && at > 0 {
			st.Turn = at
		}
	case "assistant":
		u := l.Message.Usage
		if u == nil || l.Message.Model == "" || l.Message.Model == "<synthetic>" {
			return piece{}, false
		}
		now := tokens{u.Input, u.Output, u.CacheRead, u.CacheWrite}
		d := now
		if l.Message.ID != "" && l.Message.ID == st.ID {
			d = now.over(st.Seen)
			now = tokens{max(now.In, st.Seen.In), max(now.Out, st.Seen.Out), max(now.CR, st.Seen.CR), max(now.CW, st.Seen.CW)}
		}
		st.ID, st.Seen = l.Message.ID, now
		if d.zero() {
			return piece{}, false
		}
		return piece{turn: st.Turn, at: at, model: l.Message.Model, t: d}, true
	}
	return piece{}, false
}

// prompt: a user message's content is something said, not only tools' results.
func prompt(content json.RawMessage) bool {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s != ""
	}
	var parts []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(content, &parts) != nil {
		return false
	}
	for _, p := range parts {
		if p.Type != "tool_result" {
			return true
		}
	}
	return false
}

// Codex: ~/.codex/sessions/…/rollout-*.jsonl. A turn begins at task_started (turn_started; an
// older one's user_message); token_count gives the session's running total, whose growth is the
// usage (lines said twice add nothing); turn_context says the model. Input counts the cached
// tokens too (agent/codex breakdown.tokens).
func codexLine(st *state, b []byte) (piece, bool) {
	var l struct {
		Timestamp string          `json:"timestamp"`
		Type      string          `json:"type"`
		Payload   json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(b, &l) != nil || len(l.Payload) == 0 {
		return piece{}, false
	}
	at := ms(l.Timestamp)
	switch l.Type {
	case "turn_context":
		var p struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(l.Payload, &p) == nil && p.Model != "" {
			st.Model = p.Model
		}
	case "event_msg":
		var p struct {
			Type string `json:"type"`
			Info *struct {
				Total *struct {
					Input      int64 `json:"input_tokens"`
					Cached     int64 `json:"cached_input_tokens"`
					CacheWrite int64 `json:"cache_write_input_tokens"`
					Output     int64 `json:"output_tokens"`
				} `json:"total_token_usage"`
			} `json:"info"`
		}
		if json.Unmarshal(l.Payload, &p) != nil {
			return piece{}, false
		}
		switch p.Type {
		case "task_started", "turn_started":
			if at > 0 {
				st.Turn, st.Open = at, true
			}
		case "user_message":
			if !st.Open && at > 0 {
				st.Turn, st.Open = at, true
			}
		case "token_count":
			if p.Info == nil || p.Info.Total == nil {
				return piece{}, false
			}
			t := p.Info.Total
			now := tokens{max(t.Input-t.Cached, 0), t.Output, t.Cached, t.CacheWrite}
			d := now.over(st.Seen)
			if now.In < st.Seen.In || now.Out < st.Seen.Out || now.CR < st.Seen.CR {
				d = now // a total begun again
			}
			st.Seen, st.Open = now, false
			if d.zero() {
				return piece{}, false
			}
			return piece{turn: st.Turn, at: at, model: st.Model, t: d}, true
		}
	}
	return piece{}, false
}

// pi: ~/.pi/agent/sessions/…/<time>_<id>.jsonl. Each assistant message once, with its usage and
// what it cost; a user message begins a turn. The model is provider/id, as its driver names it.
func piLine(st *state, b []byte) (piece, bool) {
	var l struct {
		Type      string `json:"type"`
		Timestamp string `json:"timestamp"`
		Message   *struct {
			Role     string `json:"role"`
			Provider string `json:"provider"`
			Model    string `json:"model"`
			Usage    *struct {
				Input      int64 `json:"input"`
				Output     int64 `json:"output"`
				CacheRead  int64 `json:"cacheRead"`
				CacheWrite int64 `json:"cacheWrite"`
				Cost       *struct {
					Total float64 `json:"total"`
				} `json:"cost"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil || l.Type != "message" || l.Message == nil {
		return piece{}, false
	}
	at := ms(l.Timestamp)
	switch m := l.Message; m.Role {
	case "user":
		if at > 0 {
			st.Turn = at
		}
	case "assistant":
		if m.Usage == nil {
			return piece{}, false
		}
		t := tokens{m.Usage.Input, m.Usage.Output, m.Usage.CacheRead, m.Usage.CacheWrite}
		if t.zero() {
			return piece{}, false
		}
		model := m.Model
		if m.Provider != "" && model != "" {
			model = m.Provider + "/" + model
		}
		p := piece{turn: st.Turn, at: at, model: model, t: t}
		if m.Usage.Cost != nil && m.Usage.Cost.Total > 0 {
			c := m.Usage.Cost.Total
			p.cost = &c
		}
		return p, true
	}
	return piece{}, false
}
