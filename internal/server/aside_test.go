package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/satori"
)

// listed: channel.list as as reads it (all: _data.all) has channel id.
func (l *live) listed(as, id string, all bool) bool {
	l.t.Helper()
	body := map[string]any{}
	if all {
		body["_data"] = map[string]any{"all": true}
	}
	var out satori.List[satori.Channel]
	l.wantSat(200, as, "channel.list", body, &out)
	return slices.ContainsFunc(out.Data, func(c satori.Channel) bool { return c.ID == id })
}

// shown are channel id's messages as as reads them with message.list (all: _data.all), each
// "<id> <content>", and each's _data.
func (l *live) shown(as, id string, all bool, q string) ([]string, []satori.LogData) {
	l.t.Helper()
	body := map[string]any{"channel_id": id, "limit": 200}
	data := map[string]any{}
	if all {
		data["all"] = true
	}
	if q != "" {
		data["q"] = q
	}
	body["_data"] = data
	var out satori.BidiList[satori.Message]
	l.wantSat(200, as, "message.list", body, &out)
	var words []string
	var ds []satori.LogData
	for _, m := range out.Data {
		var d satori.LogData
		raw, _ := json.Marshal(m.Data)
		_ = json.Unmarshal(raw, &d)
		words, ds = append(words, m.ID+" "+m.Content), append(ds, d)
	}
	return words, ds
}

// has: one of words has part.
func has(words []string, part string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, part) })
}

// nothingIn: no message is written under session id's own id, as if it were a channel.
func (l *live) nothingIn(id string) {
	l.t.Helper()
	if ms, _ := l.s.ch.List(id, 0, -1, 50); len(ms) != 0 {
		var words []string
		for _, m := range ms {
			words = append(words, m.Text)
		}
		l.t.Errorf("written under the session %s: %q", id, words)
	}
}

// A session's words are written where it was called, in that turn, and nowhere else
// (docs/route.md): not under its own id. What a person says to the session alone is said in
// a channel made for it, and answered there. Each channel reads what was said in it, the rows
// their own last words; a restart's catch-up reads the agent's record.
func TestWordsWhereCalled(t *testing.T) {
	t.Parallel()
	l, ch, second := two(t)
	_, r := l.send("web", ch, api.Send{Text: "@claude2 over there"})
	reply := fmt.Sprintf("ok: #%d: @claude2 over there", r.Seq)
	l.waitSaid("web", ch, reply)
	l.idle(second)
	l.settled(second)
	l.noCalls(second)
	code, own := l.send("web", second, api.Send{Text: "you alone"})
	room := own.Session
	if code != 200 || room == "" || room == second || room == ch {
		t.Fatalf("said to the session: %d %+v", code, own)
	}
	alone := fmt.Sprintf("ok: #%d: you alone", own.Seq)
	l.waitSaid("web", room, alone)
	l.idle(second)
	l.settled(second)
	l.nothingIn(second)
	for _, as := range []string{"web", "socket"} {
		if words, _ := l.shown(as, room, false, ""); !has(words, alone) || !has(words, fmt.Sprintf("%d you alone", own.Seq)) || has(words, reply) {
			t.Errorf("%s reads the channel made for it: %q", as, words)
		}
		if words, _ := l.shown(as, ch, false, ""); !has(words, reply) || has(words, alone) {
			t.Errorf("%s reads the other channel: %q", as, words)
		}
		if found, _ := l.shown(as, ch, false, "over there"); !has(found, reply) {
			t.Errorf("%s does not find its words where they were said: %q", as, found)
		}
	}
	var un api.ChannelUnreads
	l.want(200, "web", "GET", "/v1/internal/unread", nil, &un)
	if u, ok := un[second]; ok && u.N != 0 {
		t.Errorf("unread under the session: %+v", u)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		last := map[string]string{}
		for _, ss := range l.sessions("web") {
			if ss.Last != nil {
				last[ss.ID] = ss.Last.Text
			}
		}
		if strings.Contains(last[room], "you alone") && strings.Contains(last[ch], "over there") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the rows' last words: the channel made for it %q, the other %q", last[room], last[ch])
		}
	}
	if text, _, ok := l.s.lastSaidSince(second, 0); !ok || !strings.HasPrefix(text, alone) {
		t.Errorf("the last it said, as the catch-up reads it: %q %v", text, ok)
	}
}
