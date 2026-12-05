package channel

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kumoSleeping/iridium/internal/activity"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/store"
)

// records are sessions with a record of one block a line, offsets 10 apart, read 3 at a time
// (the latest: the last 3).
type records struct {
	mu     sync.Mutex
	blocks map[string][]api.Block
}

func (r *records) add(id string, b api.Block) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b.At = fmt.Sprintf("%d.0", len(r.blocks[id])*10)
	r.blocks[id] = append(r.blocks[id], b)
}

func (r *records) State(id string) (*api.SessionState, error) {
	if _, ok := r.blocks[id]; !ok {
		return nil, errors.New("no such session")
	}
	return &api.SessionState{Session: api.Session{ID: id}}, nil
}

func (r *records) Messages(id string, before, after int64) (api.MessagePage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	bs := r.blocks[id]
	if after < 0 && before < 0 { // the latest
		lo := max(len(bs)-3, 0)
		return api.MessagePage{Blocks: append([]api.Block{}, bs[lo:]...), Start: int64(lo * 10), End: int64(len(bs) * 10)}, nil
	}
	lo := min(int(max(after, 0)+9)/10, len(bs))
	hi := min(lo+3, len(bs))
	return api.MessagePage{Blocks: append([]api.Block{}, bs[lo:hi]...), Start: after, End: int64(hi * 10)}, nil
}

func (r *records) Full(id, at string) (string, error) { return "", errors.New("gone") }

func rig(t *testing.T) (*Service, *records, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "iridium.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &records{blocks: map[string][]api.Block{}}
	s := New(st, r, t.Logf)
	s.Numbered = true // the nicks as the tests read them (claude2); TestDefaultNick has the others
	return s, r, st
}

func texts(ms []Message) string {
	out := ""
	for _, m := range ms {
		out += fmt.Sprintf("%d:%s:%s ", m.Seq, m.Kind, m.Text)
	}
	return out
}

// What an agent writes in a turn is written in the channel that called it (docs/route.md): the
// message made as its turn began (of no words) takes its first words; written whole, it is no
// longer being written; its turn's last is final. Nothing of it is written in a channel under
// its session's id.
func TestBegin(t *testing.T) {
	s, r, _ := rig(t)
	r.blocks["s1"] = nil
	pre, err := s.BeginWork("room", "s1", Work{Running: true, At: 1})
	if err != nil || pre.Seq != 1 || pre.Kind != KindWork || pre.Author != "agent:s1" || pre.D.Session != "s1" {
		t.Fatalf("begin work: %v %+v", err, pre)
	}
	m, err := s.Begin("room", "s1", "hel", true, pre.Seq)
	if err != nil || m.Seq != pre.Seq || m.Kind != KindSaid || !m.D.Writing || m.D.Work != nil {
		t.Fatalf("its first words: %v %+v", err, m)
	}
	if m, ok := s.Wrote("room", m.Seq, "hello"); !ok || m.Text != "hello" || m.D.Writing {
		t.Errorf("wrote: %v %+v", ok, m)
	}
	// Words of no message made for them: a message of their own, after.
	next, err := s.Begin("room", "s1", "and more", false, 0)
	if err != nil || next.Seq != 2 {
		t.Fatalf("next: %v %+v", err, next)
	}
	if fin := s.Final(next); !fin.D.Final {
		t.Error("not final")
	}
	w, err := s.BeginWork("room", "s1", Work{Steps: 1, Tool: "Bash", Running: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.SetWork("room", w.Seq, func(w *Work) { w.Steps++; w.Running = false }); !ok || got.D.Work.Steps != 2 {
		t.Errorf("work: %+v", got)
	}
	s.Forget("room", w.Seq)
	if ms, _ := s.List("room", 0, -1, 0); texts(ms) != "1:said:hello 2:said:and more " {
		t.Errorf("the channel: %s", texts(ms))
	}
	if n := s.End("s1"); n != 0 {
		t.Errorf("written under its session's id: %d", n)
	}
}

// What a person sends is said once; taken back, its number is not used again and the same input
// sent again is a new message.
func TestSay(t *testing.T) {
	s, _, _ := rig(t)
	m, isNew, err := s.Say(Message{ChannelMessage: store.ChannelMessage{Channel: "room", Author: "u1", Kind: KindUser, Text: "q", Ref: "in1"}})
	if err != nil || !isNew || m.Seq != 1 {
		t.Fatalf("said: %v %v %+v", err, isNew, m)
	}
	if _, isNew, _ := s.Say(Message{ChannelMessage: store.ChannelMessage{Channel: "room", Author: "u1", Kind: KindUser, Text: "q", Ref: "in1"}}); isNew {
		t.Error("said twice")
	}
	s.Unsay("room", 1)
	m, isNew, _ = s.Say(Message{ChannelMessage: store.ChannelMessage{Channel: "room", Author: "u1", Kind: KindUser, Text: "q", Ref: "in1"}})
	if !isNew || m.Seq != 2 {
		t.Errorf("after taking back: %v %+v", isNew, m)
	}
}

// What an agent has done since it last spoke is what its record has after its last words.
func TestDoing(t *testing.T) {
	s, r, _ := rig(t)
	r.add("s1", api.Block{Kind: api.BlockKindUser, Text: "go", ID: "in1"})
	r.add("s1", api.Block{Kind: api.BlockKindTool, Name: "Bash", Input: `{"command":"go test ./..."}`, Time: 1000})
	r.add("s1", api.Block{Kind: api.BlockKindAssistant, Text: "fixed", Time: 4000})
	r.add("s1", api.Block{Kind: api.BlockKindTool, Name: "Read", Input: `{"file_path":"/w/a.go"}`, Time: 5000})
	r.add("s1", api.Block{Kind: api.BlockKindTool, Name: "Edit", Input: `{"file_path":"/w/a.go","old_string":"a","new_string":"a\nb"}`, Time: 6000})
	if d := s.Doing("s1"); d.Read != 1 || d.Bash != 0 || len(d.Files) != 1 || d.Files[0].Add != 2 || d.First != 5000 {
		t.Errorf("doing: %+v", d)
	}
	r.add("s1", api.Block{Kind: api.BlockKindAssistant, Text: "read it"})
	if d := s.Doing("s1"); !d.Empty() {
		t.Errorf("after speaking: %+v", d)
	}
}

// Messages are found by their words: Chinese by any two characters in a row, paths by their
// parts, and by the files their agent changed.
func TestSearch(t *testing.T) {
	s, _, _ := rig(t)
	say := func(author, kind, text string, d Data) {
		if _, _, err := s.Say(Message{ChannelMessage: store.ChannelMessage{Channel: "room", Author: author, Kind: kind, Text: text}, D: d}); err != nil {
			t.Fatal(err)
		}
	}
	say("t1", KindUser, "看一下上下文压缩的权限问题", Data{})
	say("agent:s1", KindSaid, "Fixed the Passkey gate.", Data{Session: "s1", Activity: &activity.Activity{Files: []activity.File{{Path: "/w/internal/store/store.go", Add: 1, Del: 1}}}})
	say("agent:s1", KindSaid, "无关的一句", Data{Session: "s1"})
	for words, want := range map[string]string{
		"权限":         "1:user:看一下上下文压缩的权限问题 ",
		"上下文压缩":      "1:user:看一下上下文压缩的权限问题 ",
		"压缩 权限":      "1:user:看一下上下文压缩的权限问题 ",
		"文上":         "",
		"passkey":    "2:said:Fixed the Passkey gate. ",
		"pass":       "2:said:Fixed the Passkey gate. ",
		"store.go":   "2:said:Fixed the Passkey gate. ",
		"gate 权限":    "",
		"句":          "3:said:无关的一句 ",
		`"; DROP --`: "",
	} {
		ms, err := s.Search("room", words, 0)
		if err != nil || texts(ms) != want {
			t.Errorf("%q: %v %q, want %q", words, err, texts(ms), want)
		}
	}
	// Taken back: not found.
	s.Unsay("room", 1)
	if ms, _ := s.Search("room", "权限", 0); len(ms) != 0 {
		t.Errorf("found what was taken back: %s", texts(ms))
	}
}

// A session is a member of channels by subscription: its nick is its own and the same in each,
// no two agents' alike. A session is no channel: none joins one, none is a member of one, and a
// channel has no agent until one joins (kumo, 2026-12-06).
func TestSubscriptions(t *testing.T) {
	s, r, st := rig(t)
	base := func(string) string { return "Claude" }
	for _, id := range []string{"a", "b", "c"} {
		r.blocks[id] = nil
	}
	for _, id := range []string{"x", "y"} {
		if err := s.Create(store.Channel{ID: id, Cwd: "/w"}); err != nil {
			t.Fatal(err)
		}
	}
	if s.In("x", "b") || s.In("a", "a") || len(s.Of("b")) != 0 {
		t.Fatalf("before anyone joined")
	}
	if ms, err := s.Members("a"); !errors.Is(err, ErrChannel) || ms != nil {
		t.Errorf("a session's members: %+v %v", ms, err)
	}
	if _, err := s.Join("a", "b", nil, "", base); !errors.Is(err, ErrChannel) {
		t.Errorf("joining a session: %v", err)
	}
	m, err := s.Join("x", "b", nil, "", base)
	if err != nil || m.Nick != "claude" || m.Triggers != "[]" {
		t.Fatalf("join: %+v %v", m, err)
	}
	if _, err := s.Join("x", "b", nil, "", base); !errors.Is(err, ErrMember) {
		t.Errorf("joining twice: %v", err)
	}
	if _, err := s.Join("x", "a", nil, "", base); err != nil {
		t.Fatal(err)
	}
	ms, _ := s.Members("x")
	if len(ms) != 3 || ms[0].Member != Everyone || ms[1].Session != "b" || ms[2].Nick != "claude2" || ms[2].Session != "a" {
		t.Fatalf("members: %+v", ms)
	}
	// The same nick in another channel; a third agent's is its own.
	if m, err := s.Join("y", "b", EveryoneOn, "", base); err != nil || m.Nick != "claude" {
		t.Fatalf("join another: %+v %v", m, err)
	}
	if _, err := s.Join("y", "c", nil, "", base); err != nil {
		t.Fatal(err)
	}
	if s.Nick("c") != "claude3" || fmt.Sprint(s.Of("b")) != "[x y]" || !s.In("y", "b") {
		t.Errorf("nicks and channels: %q %v", s.Nick("c"), s.Of("b"))
	}
	if err := s.SetNick("c", "CLAUDE"); !errors.Is(err, ErrNick) {
		t.Errorf("another's nick, in other case: %v", err)
	}
	if err := s.SetNick("c", "lead"); err != nil || s.Nick("c") != "lead" {
		t.Errorf("a new nick: %v %q", err, s.Nick("c"))
	}
	// Any agent leaves, the one it was started for too.
	if err := s.Leave("x", store.AgentMember("b")); err != nil || s.In("x", "b") {
		t.Errorf("leave: %v", err)
	}
	if err := s.Leave("x", store.AgentMember("b")); !errors.Is(err, ErrNoMember) {
		t.Errorf("leaving twice: %v", err)
	}

	// A channel made, renamed, taken away.
	if err := s.Create(store.Channel{ID: "room", Name: "Room", Cwd: "/w"}); err != nil {
		t.Fatal(err)
	}
	if c, ok := s.Channel("room"); !ok || c.Name != "Room" || s.In("room", "room") {
		t.Fatalf("channel: %+v %v", c, ok)
	}
	if ms, _ := s.Members("room"); len(ms) != 1 || ms[0].Member != Everyone || len(s.Agents("room")) != 0 {
		t.Errorf("a new channel's members: %+v", ms)
	}
	if _, err := s.Join("room", "a", nil, "", base); err != nil || fmt.Sprint(s.Agents("room")) != "[a]" {
		t.Errorf("joining a channel: %v %v", err, s.Agents("room"))
	}
	if _, _, err := s.Say(Message{ChannelMessage: store.ChannelMessage{Channel: "room", Author: "web", Kind: KindUser, Text: "hi"}}); err != nil || s.End("room") != 1 {
		t.Errorf("say: %v", err)
	}
	if err := s.Rename("a", "A"); !errors.Is(err, ErrChannel) {
		t.Errorf("renaming a session: %v", err)
	}
	if err := s.Remove("room"); err != nil || fmt.Sprint(s.Of("a")) != "[x]" {
		t.Errorf("remove: %v %v", err, s.Of("a"))
	}
	if _, ok := s.Channel("room"); ok {
		t.Errorf("still there")
	}
	// Reading the store anew gives the same.
	s2 := New(st, r, t.Logf)
	s2.Numbered = true
	if s2.Nick("b") != "claude" || fmt.Sprint(s2.Of("b")) != "[y]" {
		t.Errorf("read anew: %q %v", s2.Nick("b"), s2.Of("b"))
	}
}

// A nick given by default: the harness's name and four hex digits of the session, more while
// taken (kumo, 2026-11-16: not claude2); one so made is told apart from one chosen.
func TestDefaultNick(t *testing.T) {
	taken := map[string]bool{"Claude-b134": true}
	if n := DefaultNick("claude", "b134e2f0-aaaa", func(n string) bool { return taken[n] }); n != "Claude-b134e" {
		t.Errorf("taken: %q", n)
	}
	if n := DefaultNick("dsh", "session-c54bdf12", func(string) bool { return false }); n != "DeepSeek-c54b" {
		t.Errorf("dsh: %q", n)
	}
	if n := NickWithID("克劳德大小姐", "e4446f91-bd02", func(string) bool { return false }); n != "克劳德大小姐-e444" {
		t.Errorf("a role's name taken: %q", n)
	}
	if n := NickWithID(strings.Repeat("长", 32), "e4446f91", func(string) bool { return false }); len([]rune(n)) != 32 || !strings.HasSuffix(n, "长-e444") {
		t.Errorf("a long name taken: %q", n)
	}
	few := func(n string) bool { return n == "tester-ab12" }
	if n := NickWithID("tester", "xyz-ab12", few); len(n) != len("tester-0000") || !strings.HasPrefix(n, "tester-") || n == "tester-ab12" || strings.Trim(n[7:], "0123456789abcdef") != "" {
		t.Errorf("an id of few digits, all taken: %q", n)
	}
	if IsDefaultNick("Fable-fd54") {
		t.Error("a role's name with digits after it taken for one of Iridium's")
	}
	if !IsDefaultNick(DefaultNick("agy", "d04a1234", func(string) bool { return false })) || !IsDefaultNick("Neon-d04a") || !IsDefaultNick("Hydrogen-a13e") {
		t.Error("agy's default nicks")
	}
	if !IsDefaultNick("Claude-b134") || IsDefaultNick("大肥鱼") || IsDefaultNick("claude2") {
		t.Error("IsDefaultNick")
	}
}

// A row's subscriptions as it keeps them (a person's "all"), and checked as they are set: the
// event names from before them as theirs now.
func TestTriggersOf(t *testing.T) {
	for raw, want := range map[string]string{
		"all":                              `[{"message":{"from":["*"]}}]`,
		"[]":                               `[]`,
		"":                                 `[]`,
		`[{"event":["join"],"text":"hi"}]`: `[{"event":["join"],"text":"hi"}]`,
	} {
		if got := EncodeTriggers(TriggersOf(raw)); got != want {
			t.Errorf("%q: %s, want %s", raw, got, want)
		}
	}
	on, err := CleanOn([]api.Trigger{{Event: []string{"people", "join"}}, {Message: &api.MessageTrigger{Words: []string{" a ", "a"}}}}, "agent:me")
	if err != nil || EncodeTriggers(on) != `[{"event":["join"]},{"message":{"words":["a"]}}]` {
		t.Fatalf("%s %v", EncodeTriggers(on), err)
	}
	for _, bad := range [][]api.Trigger{
		{{Event: []string{"joinn"}}},
		{{Message: &api.MessageTrigger{From: []string{"agent:me"}}}},
		{{Cron: "61 * * * *"}},
		{{Cron: "0 9 * * *", Command: "x"}},
		{{}},
	} {
		if _, err := CleanOn(bad, "agent:me"); !errors.Is(err, ErrOn) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// A message taken back as a channel's messages are given (Given) is never stamped before a giving
// that did not see it: the taking back is whole (stamped and written) while no giving looks, and
// the giving after it sees it.
func TestRecallWhileGiven(t *testing.T) {
	s, _, _ := rig(t)
	m, _, err := s.Say(Message{ChannelMessage: store.ChannelMessage{Channel: "c", Kind: KindUser, Author: "u", Text: "secret"}})
	if err != nil {
		t.Fatal(err)
	}
	var before int64
	s.Given(func(at int64) { before = at })
	s.recalling = func() {
		if s.rmu.TryRLock() {
			s.rmu.RUnlock()
			t.Error("a giving could look while a message was being taken back")
		}
	}
	if _, err := s.Recall("c", m.Seq, "someone"); err != nil {
		t.Fatal(err)
	}
	s.Given(func(at int64) {
		if rs := s.Recalls("c", before-1); len(rs) != 1 || rs[0].Seq != m.Seq || rs[0].At < before || rs[0].At > at {
			t.Errorf("taken back, as the next giving sees it: %+v (given before at %d, now at %d)", rs, before, at)
		}
	})
}
