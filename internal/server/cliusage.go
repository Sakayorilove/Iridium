package server

import (
	"context"
	"time"

	"github.com/kumoSleeping/iridium/internal/cliusage"
	"github.com/kumoSleeping/iridium/internal/discover"
)

// CLI 补发统计 (docs/terminal-design.md 六): the CLI agents people run in this computer's web
// terminals, counted from their transcripts to whoever gave them their prompts (internal/cliusage).
// Discovery finds them; the terminals say who typed.

// startCLIUsage counts them till ctx ends, where discovery runs (s.Discover).
func (s *Server) startCLIUsage(ctx context.Context) {
	if s.Discover == nil || s.st == nil {
		return
	}
	c, err := cliusage.New(cliusage.Options{Store: s.st, Who: s.cliWho, Hosted: s.m.Hosts, Logf: s.logf})
	if err != nil {
		s.logf("cliusage: %v", err)
		return
	}
	s.Discover.SetCLI(s.termPIDs, func(cs []discover.CLI) {
		links := make([]cliusage.Link, len(cs))
		for i, x := range cs {
			links[i] = cliusage.Link{Session: x.Session, Agent: x.Agent, Path: x.Path, Term: x.Term, Started: x.Started}
		}
		c.Seen(links)
	})
	go func() {
		c.Run(ctx)
		s.Discover.SetCLI(nil, nil)
	}()
}

// termPIDs are the programs' processes of this computer's terminals still running, by terminal.
func (s *Server) termPIDs() map[int]string {
	out := map[int]string{}
	for _, t := range s.terms.List() {
		if ended, _, _ := t.Ended(); ended || t.Computer != "" {
			continue
		}
		if pid := t.Pid(); pid > 0 {
			out[pid] = t.ID
		}
	}
	return out
}

// cliWho is whom a turn begun at at in terminal id is counted to: who pressed Enter there last
// before it, else who opened it; "" a terminal no longer known.
func (s *Server) cliWho(id string, at time.Time) string {
	t := s.terms.Get(id)
	if t == nil {
		return ""
	}
	if w, ok := t.WhoTyped(at); ok {
		return w.Who
	}
	return t.Opener
}
