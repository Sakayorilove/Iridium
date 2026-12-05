package discover

import (
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
)

// CLI 补发统计 (docs/terminal-design.md 六): the CLI agents a person runs in a web terminal, found
// as the other agent processes are, told to whoever counts their usage (internal/cliusage).

// CLI is a CLI agent's transcript whose process runs in a web terminal now. A subagent's
// transcript is one of its own, of the same terminal and process.
type CLI struct {
	Session string // the agent's own session id (a subagent's: its own)
	Agent   api.Agent
	Path    string // its transcript
	Term    string // the terminal, t-xxxx
	PID     int
	Started time.Time // the process's start: what its transcript has from before is not this run's
}

// SetCLI has each look at the processes tell onCLI the CLI agents that run in web terminals now
// (none: an empty list), Iridium's own sessions left out. termPIDs: each terminal's program's
// process on this computer, by its terminal (a process under it is in that terminal, whether or
// not its environment says so). Either may be called while the index runs; neither may call it.
func (x *Index) SetCLI(termPIDs func() map[int]string, onCLI func([]CLI)) {
	x.cliMu.Lock()
	x.termPIDs, x.onCLI = termPIDs, onCLI
	x.cliMu.Unlock()
}

// cliHooks are SetCLI's, the terminals' processes asked for now: nil, nil before it.
func (x *Index) cliHooks() (map[int]string, func([]CLI)) {
	x.cliMu.Lock()
	f, on := x.termPIDs, x.onCLI
	x.cliMu.Unlock()
	if on == nil {
		return nil, nil
	}
	var pids map[int]string
	if f != nil {
		pids = f()
	}
	return pids, on
}

// termOf is the web terminal process pid runs in: its environment's IRIDIUM_TERM (it outlives a
// setsid, a nohup, the terminal's end), else the terminal whose program it is or is under.
func termOf(pid int, env map[string]string, all map[int]*proc, termPIDs map[int]string) string {
	if t := env[envTerm]; t != "" {
		return t
	}
	for up, n := pid, 0; up > 1 && n < 64; n++ {
		if t := termPIDs[up]; t != "" {
			return t
		}
		p := all[up]
		if p == nil {
			break
		}
		up = p.st.PPid
	}
	return ""
}

// clisLocked are the CLI agents in found that run in web terminals, with their transcripts (and
// their subagents'): not Iridium's own, and not one whose transcript is not seen yet. x.mu held.
func (x *Index) clisLocked(found map[string]running, all map[int]*proc) []CLI {
	var out []CLI
	for s, r := range found {
		if r.term == "" || r.ours {
			continue
		}
		var started time.Time
		if p := all[r.pid]; p != nil {
			started = p.st.Started
		}
		if e := x.entries[s]; e != nil && e.machine == "" {
			out = append(out, CLI{Session: s, Agent: r.agent, Path: e.path, Term: r.term, PID: r.pid, Started: started})
		}
		for id, e := range x.entries {
			if e.sub && e.parent == s && e.machine == "" {
				out = append(out, CLI{Session: id, Agent: e.agent, Path: e.path, Term: r.term, PID: r.pid, Started: started})
			}
		}
	}
	return out
}
