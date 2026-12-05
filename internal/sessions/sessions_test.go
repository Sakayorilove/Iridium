package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/access"
	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/ctx/assemble"
	"github.com/kumoSleeping/iridium/internal/hub"
	"github.com/kumoSleeping/iridium/internal/session"
)

// pipe is two Conns, each reading what the other writes.
type pipe struct {
	in, out chan Msg
	gone    chan struct{} // closed: B's end hangs up
}

func pipes() (*pipe, *pipe) {
	a, b := make(chan Msg, 64), make(chan Msg, 64)
	return &pipe{in: a, out: b, gone: make(chan struct{})}, &pipe{in: b, out: a, gone: make(chan struct{})}
}

func (p *pipe) Read(ctx context.Context) (Msg, error) {
	select {
	case <-p.gone:
		return Msg{}, errClosed
	case m := <-p.in:
		// As over the wire: JSON both ways.
		b, _ := json.Marshal(m)
		var out Msg
		return out, json.Unmarshal(b, &out)
	case <-ctx.Done():
		return Msg{}, ctx.Err()
	}
}

func (p *pipe) Write(ctx context.Context, m Msg) error {
	select {
	case p.out <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// fake is a Sessions of one session, "s1": what it was asked, kept.
type fake struct {
	Sessions // the rest: not asked
	mu       sync.Mutex
	effort   string
	sent     []string
	images   int
	call     session.Call
	line     string
	watch    []func(session.Notice)
}

func (f *fake) State(id string) (*api.SessionState, error) {
	if id != "s1" {
		return nil, session.ErrNotFound
	}
	return &api.SessionState{Session: api.Session{ID: id, Agent: api.AgentClaude}, Effort: f.effort}, nil
}
func (f *fake) SetEffort(ctx context.Context, id, e string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.effort = e
	return nil
}
func (f *fake) SendAs(ctx context.Context, id, want, text string, call session.Call, steer bool, images ...agent.Image) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, text)
	f.call = call
	f.images = len(images)
	return want, true, nil
}
func (f *fake) SendIfRunning(ctx context.Context, id, want string, line assemble.Injection) (bool, error) {
	f.line = line.String()
	return true, nil
}
func (f *fake) Interrupt(ctx context.Context, id string) error {
	return &access.Denied{Reason: "not yours"}
}
func (f *fake) Quota(ctx context.Context, id string, refresh bool) (*api.AgentQuota, error) {
	return &api.AgentQuota{Agent: api.AgentClaude, Account: "a", Live: refresh}, nil
}
func (f *fake) Usage(ctx context.Context, id string, ask UsageAsk) (api.Usage, error) {
	return api.Usage{Days: make([]string, ask.Days), Rows: []api.UsageRow{{Day: ask.By, Terminal: id, Input: 7}}}, nil
}
func (f *fake) Watch(w func(session.Notice)) { f.watch = append(f.watch, w) }

// none is this Iridium's own, with no session.
type none struct{ fake }

func (n *none) State(id string) (*api.SessionState, error) { return nil, session.ErrNotFound }

type peer struct {
	owns    map[string]bool
	greeted chan Hello
}

func (p peer) Owns(id string) bool { return p.owns[id] }
func (p peer) Open(ctx context.Context, o Open) (string, error) {
	return "s1", nil
}
func (p peer) Close(ctx context.Context, id string) error { return nil }
func (p peer) Choices(ctx context.Context, login string) (api.AgentChoices, error) {
	if login != "claude" {
		return api.AgentChoices{}, session.ErrNotFound
	}
	return api.AgentChoices{Models: []api.Model{{Value: "opus"}}, Efforts: []string{"high"}}, nil
}
func (p peer) From(c session.Call) string { return session.FromLogin("app", c.Who, "link") }
func (p peer) Ir() string                 { return "l1" }
func (p peer) Greeted(h Hello) {
	if p.greeted != nil {
		p.greeted <- h
	}
}
func (p peer) Alias(id string) string { return id }

func TestRemote(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	local := &fake{}
	feed := NewFeed(local)
	h := hub.New()
	a, b := pipes()
	greeted := make(chan Hello, 4)
	go Serve(ctx, a, local, feed, h, peer{owns: map[string]bool{"s1": true}, greeted: greeted}, "test", t.Logf)

	r := NewRouter(&none{})
	rm := r.Remote("appA")
	rm.Takes = []string{TakesIr}
	var mu sync.Mutex
	var notices []session.Notice
	states := map[string]json.RawMessage{}
	var drafts []api.DraftEvent
	r.Watch(func(n session.Notice) { mu.Lock(); notices = append(notices, n); mu.Unlock() })
	rm.OnState = func(k string, v json.RawMessage) { mu.Lock(); states[k] = v; mu.Unlock() }
	rm.OnDraft = func(d api.DraftEvent) { mu.Lock(); drafts = append(drafts, d); mu.Unlock() }
	done := make(chan error, 1)
	go func() { done <- rm.Attach(ctx, b) }()
	for !rm.Online() {
		time.Sleep(time.Millisecond)
	}

	// What B takes, told A after nothing as it connects.
	if h := <-greeted; len(h.Takes) != 0 {
		t.Fatalf("greeted first: %+v", h)
	}
	if h := <-greeted; len(h.Takes) != 1 || h.Takes[0] != TakesIr {
		t.Fatalf("greeted: %+v", h)
	}
	// Asked by ID: not that Iridium's before Put.
	if _, err := r.State("s1"); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("not put: %v", err)
	}
	// What a login's session may start with, asked before there is one.
	if c, err := rm.Choices(ctx, "claude"); err != nil || len(c.Models) != 1 || c.Models[0].Value != "opus" {
		t.Fatalf("choices: %+v %v", c, err)
	}
	if _, err := rm.Choices(ctx, "nobody"); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("choices of none: %v", err)
	}
	id, err := rm.Open(ctx, Open{Login: "claude"})
	if err != nil || id != "s1" {
		t.Fatalf("open: %q %v", id, err)
	}
	r.Put(id, "appA")
	if r.Far(id) != "appA" {
		t.Fatal("not far")
	}
	if err := r.SetEffort(ctx, id, "high"); err != nil {
		t.Fatal(err)
	}
	st, err := r.State(id)
	if err != nil || st.Effort != "high" || st.Iridium != "appA" {
		t.Fatalf("state: %+v %v", st, err)
	}
	// Its account's quota is where it runs.
	if q, err := r.Quota(ctx, id, true); err != nil || q == nil || q.Account != "a" || !q.Live {
		t.Fatalf("quota: %+v %v", q, err)
	}
	// So is its usage: asked of it there, by what B names it, its days and buckets whole.
	if u, err := r.Usage(ctx, id, UsageAsk{Days: 7, By: "hour"}); err != nil || len(u.Days) != 7 || len(u.Rows) != 1 || u.Rows[0].Day != "hour" || u.Rows[0].Terminal != id || u.Rows[0].Input != 7 {
		t.Fatalf("usage: %+v %v", u, err)
	}
	// Variadic and an Injection cross whole.
	// The call crosses: its channel and message as B says, its source and Iridium as A names B.
	call := session.Call{Ir: "forged", Channel: "c1", Seq: 7, From: "x", Who: "u1", Name: "Ann"}
	if in, q, err := r.SendAs(ctx, id, "i1", "hi", call, false, agent.Image{MediaType: "image/png", Data: []byte{1}}); err != nil || in != "i1" || !q || local.images != 1 {
		t.Fatalf("send: %q %v %v %d", in, q, err, local.images)
	}
	if want := (session.Call{Ir: "l1", Channel: "c1", Seq: 7, From: session.FromLogin("app", "u1", "link"), Who: "u1", Name: "Ann"}); local.call != want {
		t.Fatalf("call: %+v", local.call)
	}
	if ok, err := r.SendIfRunning(ctx, id, "i2", assemble.Input("line")); err != nil || !ok || local.line != "line" {
		t.Fatalf("line: %v %v %q", ok, err, local.line)
	}
	// Errors are of their kind again.
	if err := r.Interrupt(ctx, id); !access.IsDenied(err) {
		t.Fatalf("denied: %v", err)
	}
	// Its owner's: refused there too, asked directly.
	if err := func() error {
		return rm.call(ctx, "SetMode", nil, id, "x")
	}(); err == nil {
		t.Fatal("mode set from afar")
	}
	// A session not run for it: none.
	r.Put("s2", "appA")
	if err := r.SetEffort(ctx, "s2", "low"); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("not its: %v", err)
	}
	r.Drop("s2")

	// What happens in it comes: its state (the whole of it as it is watched), a notice, what its
	// agent writes.
	h.Set("session:"+id, api.SessionState{Session: api.Session{ID: id}, Effort: "max"})
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		ok := states["session:"+id] != nil
		mu.Unlock()
		if ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, w := range local.watch {
		w(session.Notice{Session: id, Kind: session.NoticeTurnStart})
		w(session.Notice{Session: "other", Kind: session.NoticeTurnStart})
	}
	h.Draft(id, 1, 1, "hel")
	for {
		mu.Lock()
		ok := len(notices) > 0 && states["session:"+id] != nil && len(drafts) > 0
		mu.Unlock()
		if ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	if len(notices) != 1 || notices[0].Session != id {
		t.Fatalf("notices: %+v", notices)
	}
	var pushed api.SessionState
	json.Unmarshal(states["session:"+id], &pushed)
	if pushed.Effort != "max" || pushed.Iridium != "appA" {
		t.Fatalf("pushed: %+v", pushed)
	}
	if drafts[0].Text != "hel" {
		t.Fatalf("drafts: %+v", drafts)
	}
	mu.Unlock()

	// Gone: its last state, offline; calls refused at once.
	close(b.gone)
	<-done
	if st, err := r.State(id); err != nil || !st.Offline || st.Effort != "max" {
		t.Fatalf("offline: %+v %v", st, err)
	}
	if err := r.SetEffort(ctx, id, "low"); !errors.Is(err, ErrOffline) {
		t.Fatalf("offline call: %v", err)
	}
}

// Every method of Sessions crosses: the reflection finds it, and the list A says has it.
func TestMethods(t *testing.T) {
	ms := Methods()
	for _, m := range []string{"State", "SendAs", "AnswerCard", "SetUltracode", "Open", "Close", "Choices"} {
		found := false
		for _, x := range ms {
			found = found || x == m
		}
		if !found {
			t.Fatalf("%s missing from %v", m, ms)
		}
	}
	for m := range PeerMay {
		if _, ok := sessionsType.MethodByName(m); !ok {
			t.Fatalf("PeerMay names %s, no method of Sessions", m)
		}
	}
	if len(missing(Hello{Methods: ms})) != 0 {
		t.Fatal("missing from its own")
	}
}
