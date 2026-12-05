package server

import (
	"testing"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/satori"
)

// A message written live or an ask, as an Iridium before 0.2.108 sent its agents' words by, is
// refused: never taken as words said to the channel's agents.
func TestOldMirrorRefused(t *testing.T) {
	t.Parallel()
	l := start(t)
	var room satori.Channel
	l.wantSat(200, "web", "channel.create", map[string]any{"data": map[string]any{"name": "room"}, "_data": map[string]any{"cwd": l.work}}, &room)
	var bot api.Token
	l.want(200, "socket", "POST", "/v1/internal/apps", api.NewApp{Name: "bot"}, &bot)
	l.nameIn(room.ID, bot.App.ID)
	for _, d := range []map[string]any{{"writing": true}, {"ask": map[string]any{"kind": "question"}}} {
		if code := l.sat(bot.Token, "message.create", map[string]any{"channel_id": room.ID, "content": "hel", "_data": d}, nil); code != 400 {
			t.Errorf("%v: %d", d, code)
		}
	}
	l.wantSat(200, bot.Token, "message.create", map[string]any{"channel_id": room.ID, "content": "hello"}, nil)
}
