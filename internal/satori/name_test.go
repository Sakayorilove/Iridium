package satori

import (
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
)

// A session goes by its harness, model and effort; agy's by its model and effort alone, as its
// models say whose they are.
func TestSessionName(t *testing.T) {
	for _, c := range []struct {
		st   api.SessionState
		want string
	}{
		{api.SessionState{Agent: api.AgentClaude, Model: "opus", Models: []api.Model{{Value: "opus", Name: "Claude Opus 5.5"}}, Effort: "high"}, "Claude Opus 5.5 High"},
		// Its own model resolved (claude-…): the model alone, no "Claude" before it (kumo, 2026-12-03).
		{api.SessionState{Agent: api.AgentClaude, Model: "opus", Models: []api.Model{{Value: "opus", Name: "Claude Opus 5.5", Resolved: "claude-opus-5-5"}}, Effort: "high"}, "Opus 5.5 High"},
		{api.SessionState{Agent: api.AgentClaude, Model: "claude-fable-5-2", Effort: "medium"}, "claude-fable-5-2 Medium"},
		// Another's model through Claude Code: Claude kept before it.
		{api.SessionState{Agent: api.AgentClaude, Model: "deepseek-flash"}, "Claude deepseek-flash"},
		{api.SessionState{Agent: api.AgentAgy, Model: "gemini-4-hydrogen", Models: []api.Model{{Value: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"}}, EffortNow: "medium"}, "Gemini 4 Hydrogen Medium"},
		{api.SessionState{Agent: api.AgentAgy, Model: "claude-opus-5-5", Models: []api.Model{{Value: "claude-opus-5-5", Name: "Claude Opus 5.5"}}}, "Claude Opus 5.5"},
		{api.SessionState{Agent: api.AgentAgy}, "Antigravity"},
	} {
		if got := SessionName(c.st); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.st.Agent, c.st.Model, got, c.want)
		}
	}
}
