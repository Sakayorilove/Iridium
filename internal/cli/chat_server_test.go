package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/kumoSleeping/iridium/internal/satori"
)

// The chat at a paired computer (docs/gate.md "电脑的 TOKEN"): with no Iridium answering on this
// computer's socket, the one it is paired with (its TOKEN as its executor keeps it), its REST and
// its event stream, with the TOKEN; several: named by --server, else a list to pick from.
func TestChatServer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the join's directory as on Linux (XDG_STATE_HOME)")
	}
	var mu sync.Mutex
	seen := map[string]string{} // path: its Authorization
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = r.Header.Get("Authorization")
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/meta":
			json.NewEncoder(w).Encode(satori.Meta{Logins: []satori.Login{{Platform: "ir_web", User: &satori.User{ID: "kumo"}}}})
		case "/v1/events":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			c.Write(r.Context(), websocket.MessageText, []byte(`{"op":4}`))
			c.Close(websocket.StatusNormalClosure, "")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	tmp := t.TempDir()
	t.Setenv("IRIDIUM_SOCKET", filepath.Join(tmp, "none.sock"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	base := filepath.Join(tmp, "state", "iridium-join")
	keep := func(key, tok, url string) {
		t.Helper()
		os.MkdirAll(filepath.Join(base, "tokens"), 0o700)
		os.WriteFile(filepath.Join(base, "tokens", key), []byte(tok+"\n"), 0o600)
		if url != "" {
			os.MkdirAll(filepath.Join(base, key), 0o700)
			os.WriteFile(filepath.Join(base, key, "url"), []byte(url+"\n"), 0o600)
		}
	}
	// Kept before the address was: its key says it (loopback: http).
	keep(strings.ReplaceAll(strings.TrimPrefix(ts.URL, "http://"), ":", "-"), "ir_pc", "")

	e := newEnv(io.Discard, io.Discard)
	if err := chatEnv("", e); err != nil || e.server != ts.URL {
		t.Fatalf("the one paired: %v %q", err, e.server)
	}
	if lg, err := e.login(); err != nil || lg.User.ID != "kumo" {
		t.Fatalf("meta: %v %+v", err, lg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws://ir/v1/events", &websocket.DialOptions{HTTPClient: e.hc})
	if err != nil {
		t.Fatal(err)
	}
	if _, b, err := ws.Read(ctx); err != nil || string(b) != `{"op":4}` {
		t.Fatalf("the stream: %v %s", err, b)
	}
	ws.CloseNow()
	mu.Lock()
	if seen["/v1/meta"] != "Bearer ir_pc" || seen["/v1/events"] != "Bearer ir_pc" {
		t.Errorf("the TOKEN: %v", seen)
	}
	mu.Unlock()

	// Two: one named (by its name or address), or a list to pick from.
	keep("ir.example.com", "ir_other", "https://ir.example.com")
	var many *errServers
	if err := chatEnv("", newEnv(io.Discard, io.Discard)); !errors.As(err, &many) || len(many.List) != 2 || many.List[1].Name != "ir.example.com" {
		t.Fatalf("two: %v", err)
	}
	for _, arg := range []string{"ir.example.com", "https://ir.example.com/", "IR.example.com"} {
		e := newEnv(io.Discard, io.Discard)
		if err := chatEnv(arg, e); err != nil || e.server != "https://ir.example.com" {
			t.Errorf("--server %s: %v %q", arg, err, e.server)
		}
	}
	if err := chatEnv("nowhere.example.com", newEnv(io.Discard, io.Discard)); err == nil {
		t.Error("--server not paired with")
	}
	// The TOKEN goes to its Iridium only.
	if _, err := e.hc.Get("http://elsewhere/v1/meta"); err == nil {
		t.Error("a request to another host went")
	}
}
