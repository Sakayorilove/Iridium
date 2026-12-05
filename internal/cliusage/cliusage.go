// Package cliusage is CLI 补发统计 (docs/terminal-design.md 六; kumo, 2026-12-06): a CLI agent
// (Claude Code, Codex, pi) a person runs in a web terminal is counted after the fact, from its
// transcript, to whoever gave it its prompt there. Nothing is stopped or limited: its rows are
// usage rows like a hosted turn's, of source store.SourceCLI, priced as those are.
//
// Discovery says which agent processes run in a web terminal (discover.CLI); each of their
// transcripts is read from where it was left (store.CLICursor), whole lines only, and each turn's
// usage by model is one row, at the time its prompt was written, counted to the one who pressed
// Enter in the terminal last before it (term.Terminal.WhoTyped), else who opened it. Iridium's own
// sessions are never read: their turns are counted by their drivers.
package cliusage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/store"
)

// Link is a transcript of a CLI agent whose process runs in a web terminal now (discover.CLI).
type Link struct {
	Session string
	Agent   api.Agent
	Path    string
	Term    string
	Started time.Time
}

// Store is what the counter keeps: the cursors, the rows written with them.
type Store interface {
	CLICursors(since int64) ([]store.CLICursor, error)
	SetCLICursor(c store.CLICursor, us ...store.Usage) error
	DropCLICursors(before int64) error
}

type Options struct {
	Store Store
	// Who is whom a turn begun at at in terminal term is counted to: who pressed Enter there last
	// before it, else who opened it; "" the terminal is not known (gone): the cursor's last.
	Who func(term string, at time.Time) string
	// Hosted: session (an agent's own id) is one of Iridium's: never read here.
	Hosted func(session string) bool
	Logf   func(string, ...any)
}

// Every: how often what is known is read again, besides each look at the processes. Kept: how
// long a cursor not read stays; Resume: a cursor read this recently is read to its end at start.
var (
	Every  = 10 * time.Second
	Kept   = 30 * 24 * time.Hour
	Resume = 48 * time.Hour
)

// most is the most of a transcript read in one pass; the rest the next.
const most = 16 << 20

// headSize: the first bytes of a transcript, whose hash tells another file under its path.
const headSize = 4 << 10

// Counter reads the transcripts of the CLI agents run in web terminals.
type Counter struct {
	o    Options
	kick chan struct{}

	mu      sync.Mutex
	links   map[string]Link // by path, as last seen
	finish  map[string]bool // read to its end once more: its process gone, or read before a restart
	cursors map[string]store.CLICursor
	hosted  map[string]bool // told once in the log
}

// New is a counter of what st kept: the cursors read in the last Resume are read to their end
// once (what was written while Iridium was down); those not read in Kept are forgotten.
func New(o Options) (*Counter, error) {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	c := &Counter{o: o, kick: make(chan struct{}, 1), links: map[string]Link{}, finish: map[string]bool{}, cursors: map[string]store.CLICursor{}, hosted: map[string]bool{}}
	now := time.Now()
	if err := o.Store.DropCLICursors(now.Add(-Kept).UnixMilli()); err != nil {
		return nil, err
	}
	all, err := o.Store.CLICursors(0)
	if err != nil {
		return nil, err
	}
	for _, cur := range all {
		c.cursors[cur.Path] = cur
		if cur.At >= now.Add(-Resume).UnixMilli() {
			c.finish[cur.Path] = true
		}
	}
	return c, nil
}

// Seen is the CLI agents that run in web terminals now (each look at the processes): one no
// longer there is read to its end once more.
func (c *Counter) Seen(links []Link) {
	now := map[string]Link{}
	for _, l := range links {
		if l.Path != "" && l.Term != "" {
			now[l.Path] = l
		}
	}
	c.mu.Lock()
	for p := range c.links {
		if _, ok := now[p]; !ok {
			c.finish[p] = true
		}
	}
	c.links = now
	c.mu.Unlock()
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// Run reads as it is kicked (Seen) and every Every, till ctx ends.
func (c *Counter) Run(ctx context.Context) {
	t := time.NewTicker(Every)
	defer t.Stop()
	c.Pass()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.kick:
		case <-t.C:
		}
		c.Pass()
	}
}

// Pass reads every transcript known to grow: those running in a terminal, and those to finish.
// Run's alone (one at a time); tests call it.
func (c *Counter) Pass() {
	c.mu.Lock()
	links := make([]Link, 0, len(c.links))
	for _, l := range c.links {
		links = append(links, l)
	}
	var finish []string
	for p := range c.finish {
		if _, live := c.links[p]; !live {
			finish = append(finish, p)
		}
	}
	clear(c.finish)
	c.mu.Unlock()
	for _, l := range links {
		c.read(l.Path, &l)
	}
	for _, p := range finish {
		c.read(p, nil)
	}
}

// read reads path from where it was left: l the agent process that writes it now, nil none.
func (c *Counter) read(path string, l *Link) {
	c.mu.Lock()
	cur, known := c.cursors[path]
	c.mu.Unlock()
	session, term := cur.Session, cur.Term
	if l != nil {
		session, term = l.Session, l.Term
	}
	if !known && l == nil {
		return
	}
	if c.o.Hosted != nil && c.o.Hosted(session) {
		c.mu.Lock()
		told := c.hosted[session]
		c.hosted[session] = true
		c.mu.Unlock()
		if !told {
			c.o.Logf("cliusage: %s is one of Iridium's sessions, run in terminal %s: its turns there are not counted", session, term)
		}
		return
	}
	before := cur
	if l != nil {
		// A moment before its start, as the process's start is told roughly; not known, a minute
		// before now: nothing of an earlier run is taken.
		started := l.Started.UnixMilli() - 2000
		if l.Started.IsZero() {
			started = time.Now().Add(-time.Minute).UnixMilli()
		}
		switch {
		case !known:
			cur = store.CLICursor{Path: path, Session: l.Session, Agent: string(l.Agent), Term: l.Term, Since: started}
		case started > cur.Since+1000 || cur.Term != l.Term:
			// Run again (resumed in a terminal): what was written between the runs, outside the
			// terminals, is not counted.
			cur.Since, cur.Term = max(started, cur.Since), l.Term
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	size := st.Size()
	if size < cur.Offset || cur.Offset > 0 && headOf(f, cur.Offset) != cur.Head {
		// Another file under its path (rewritten, moved): read again from its start; lines from
		// before the run are not counted (Since), those read already are again (logged).
		c.o.Logf("cliusage: %s is not the file it was: read again", path)
		cur.Offset, cur.Last = 0, ""
	}
	var rows []store.Usage
	if size > cur.Offset {
		rows, err = c.lines(f, &cur, min(size, cur.Offset+most))
		if err != nil {
			c.o.Logf("cliusage: %s: %v", path, err)
			return
		}
	}
	if cur == before && known {
		return
	}
	cur.At = time.Now().UnixMilli()
	if err := c.o.Store.SetCLICursor(cur, rows...); err != nil {
		c.o.Logf("cliusage: %s: %v", path, err)
		return
	}
	c.mu.Lock()
	c.cursors[path] = cur
	c.mu.Unlock()
}

// lines reads cur's file from its offset to end (whole lines only), moves cur past them, and is
// the usage rows they make: one per turn and model.
func (c *Counter) lines(f *os.File, cur *store.CLICursor, end int64) ([]store.Usage, error) {
	b := make([]byte, end-cur.Offset)
	if _, err := f.ReadAt(b, cur.Offset); err != nil && err != io.EOF {
		return nil, err
	}
	nl := bytes.LastIndexByte(b, '\n')
	if nl < 0 {
		return nil, nil // a line still being written
	}
	b = b[:nl+1]
	var st state
	if cur.Last != "" {
		_ = json.Unmarshal([]byte(cur.Last), &st)
	}
	type key struct {
		at    int64
		model string
	}
	sums := map[key]*store.Usage{}
	var order []key
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		ln := b[:i]
		b = b[i+1:]
		p, ok := line(api.Agent(cur.Agent), &st, ln)
		if !ok || p.at < cur.Since {
			continue
		}
		at := p.turn
		if at == 0 || at < cur.Since {
			at = p.at
		}
		k := key{at, p.model}
		u := sums[k]
		if u == nil {
			u = &store.Usage{At: at, Session: cur.Session, Machine: cur.Machine, Agent: cur.Agent, Model: p.model, Source: store.SourceCLI, Term: cur.Term}
			sums[k] = u
			order = append(order, k)
		}
		u.Input += int(p.t.In)
		u.Output += int(p.t.Out)
		u.CacheRead += int(p.t.CR)
		u.CacheWrite += int(p.t.CW)
		if p.cost != nil {
			v := *p.cost
			if u.CostUSD != nil {
				v += *u.CostUSD
			}
			u.CostUSD = &v
		}
	}
	cur.Offset += int64(nl + 1)
	cur.Head = headOf(f, cur.Offset)
	last, _ := json.Marshal(st)
	cur.Last = string(last)
	rows := make([]store.Usage, 0, len(order))
	for _, k := range order {
		u := sums[k]
		who := ""
		if c.o.Who != nil {
			who = c.o.Who(cur.Term, time.UnixMilli(u.At))
		}
		if who == "" {
			who = cur.Who
		}
		cur.Who = who
		u.Terminal = who
		rows = append(rows, *u)
	}
	return rows, nil
}

// headOf is the hash of f's first min(headSize, n) bytes.
func headOf(f *os.File, n int64) string {
	b := make([]byte, min(n, headSize))
	k, _ := f.ReadAt(b, 0)
	h := sha256.Sum256(b[:k])
	return hex.EncodeToString(h[:])
}
