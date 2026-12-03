package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/webapp"
)

// browser is a browser on the public origin (https://ir.example.com) of l: its cookie.
type browser struct {
	l      *live
	cookie string
	key    *ecdsa.PrivateKey // its device's key, as its page keeps it
	device string            // its device's login's ID
}

func (b *browser) do(method, path string, body any, out any) int {
	b.l.t.Helper()
	var r io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		r = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, b.l.base+path, r)
	req.Host = "ir.example.com"
	req.Header.Set("Origin", "https://ir.example.com")
	req.Header.Set("Content-Type", "application/json")
	if b.cookie != "" {
		req.AddCookie(&http.Cookie{Name: webapp.CookieName, Value: b.cookie})
	}
	resp, err := b.l.web.Do(req)
	if err != nil {
		b.l.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == webapp.CookieName {
			b.cookie = c.Value
		}
	}
	data, _ := io.ReadAll(resp.Body)
	if out != nil {
		json.Unmarshal(data, out)
	}
	return resp.StatusCode
}

// enter takes the issued link url in a new browser with a key of its own.
func enter(l *live, url string) *browser {
	l.t.Helper()
	_, token, _ := strings.Cut(url, "#")
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	b := &browser{l: l, key: k}
	var out map[string]any
	if code := b.do("POST", "/_ir/api/join/enter", map[string]any{"token": token, "key": base64.RawURLEncoding.EncodeToString(der)}, &out); code != 200 {
		l.t.Fatalf("enter: %d %v", code, out)
	}
	b.device, _ = out["device"].(string)
	return b
}

// renew gets the browser its next cookie by its key, as its page does.
func (b *browser) renew() {
	b.l.t.Helper()
	var c map[string]string
	if code := b.do("POST", "/_ir/api/device/challenge", map[string]string{"device": b.device}, &c); code != 200 {
		b.l.t.Fatalf("challenge: %d", code)
	}
	h := sha256.Sum256([]byte("iridium-device-proof\nhttps://ir.example.com\n" + b.device + "\n" + c["nonce"]))
	r, s, _ := ecdsa.Sign(rand.Reader, b.key, h[:])
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	was := b.cookie
	if code := b.do("POST", "/_ir/api/device/renew", map[string]string{"device": b.device, "nonce": c["nonce"], "signature": base64.RawURLEncoding.EncodeToString(sig)}, nil); code != 200 || b.cookie == was {
		b.l.t.Fatalf("renew: %d", code)
	}
}

// events opens the browser's event stream watching keys: each state as it comes, and its end.
func (b *browser) events(ctx context.Context, keys ...string) (states <-chan api.StateEvent, closed <-chan struct{}) {
	b.l.t.Helper()
	ws, _, err := websocket.Dial(ctx, strings.Replace(b.l.base, "http", "ws", 1)+"/v1/events", &websocket.DialOptions{
		Host: "ir.example.com", HTTPHeader: http.Header{"Origin": {"https://ir.example.com"}, "Cookie": {webapp.CookieName + "=" + b.cookie}}})
	if err != nil {
		b.l.t.Fatal(err)
	}
	b.l.t.Cleanup(func() { ws.CloseNow() })
	ws.SetReadLimit(-1)
	id, _ := json.Marshal(map[string]any{"op": 3, "body": map[string]any{"_watch": keys}})
	ws.Write(ctx, websocket.MessageText, id)
	st, end := make(chan api.StateEvent, 64), make(chan struct{})
	go func() {
		defer close(end)
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var sig struct {
				Op   int `json:"op"`
				Body struct {
					Type string          `json:"type"`
					Data json.RawMessage `json:"data"`
				} `json:"body"`
			}
			if json.Unmarshal(data, &sig) == nil && sig.Op == 7 && sig.Body.Type == "state" {
				var e api.StateEvent
				json.Unmarshal(sig.Body.Data, &e)
				select {
				case st <- e:
				default:
				}
			}
		}
	}()
	return st, end
}

// A guest's device, on short cookies and its key: its stream begins again as its 访客模式 or
// its folder groups change, though the cookie it opened with is not its current one any more;
// locked while it was begun again, it ends at once.
func TestDeviceStreamThroughGuestChange(t *testing.T) {
	t.Parallel()
	w := newAccessWorldAs(t, true)
	l := w.l
	var inv api.Invite
	l.want(200, "socket", "POST", "/v1/internal/invites", api.NewInvite{Login: w.guest}, &inv)
	b := enter(l, inv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	states, closed := b.events(ctx, "list")
	list := func(what string, ok func(ids []string) bool) {
		t.Helper()
		for {
			select {
			case e := <-states:
				if e.Key != "list" {
					continue
				}
				var l []api.Session
				b, _ := json.Marshal(e.Value)
				json.Unmarshal(b, &l)
				ids := []string{}
				for _, x := range l {
					ids = append(ids, x.ID)
				}
				if ok(ids) {
					return
				}
			case <-closed:
				t.Fatalf("%s: the stream ended", what)
			case <-ctx.Done():
				t.Fatalf("%s: no such list came", what)
			}
		}
	}
	list("its group A", func(ids []string) bool { return slices.Contains(ids, w.a) && !slices.Contains(ids, w.b) })
	// The next cookie by its key: the stream opened with the one before goes on.
	b.renew()
	l.want(200, "socket", "PUT", "/v1/internal/apps/ir_web/logins/"+w.guest+"/guest", api.SetGuest{Guest: true, Guilds: []int64{w.groupB}}, nil)
	list("group B instead", func(ids []string) bool { return slices.Contains(ids, w.b) && !slices.Contains(ids, w.a) })
	l.want(200, "socket", "PUT", "/v1/internal/apps/ir_web/logins/"+w.guest+"/guest", api.SetGuest{Guest: false}, nil)
	list("not a guest", func(ids []string) bool { return slices.Contains(ids, w.a) && slices.Contains(ids, w.b) })
	// Guest again (its stream begun again), then locked: it ends at once.
	l.want(200, "socket", "PUT", "/v1/internal/apps/ir_web/logins/"+w.guest+"/guest", api.SetGuest{Guest: true, Guilds: []int64{w.groupA}}, nil)
	list("guest again", func(ids []string) bool { return slices.Contains(ids, w.a) && !slices.Contains(ids, w.b) })
	l.want(200, "socket", "DELETE", "/v1/internal/apps/ir_web/logins/"+w.guest+"/devices/"+b.device, nil, nil)
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("a locked device's stream, begun again, left open")
	}
	if code := b.do("GET", "/v1/internal/me", nil, nil); code != 401 {
		t.Fatalf("a locked device: %d", code)
	}
}

// 签发 again for a login there; its devices listed to it; 锁定 one ends it and its stream at
// once; a guest binds its own passkeys and authenticator (no 允许自行绑定, kumo,
// 2026-12-02), never another's.
func TestDevicesAndBind(t *testing.T) {
	t.Parallel()
	l := start(t)
	l.want(200, "socket", "PUT", "/v1/internal/public", api.SetPublic{Origin: "https://ir.example.com"}, nil)

	var inv api.Invite
	l.want(200, "socket", "POST", "/v1/internal/invites", api.NewInvite{Name: "pad", Guest: true}, &inv)
	pad := enter(l, inv.URL)
	var me api.Me
	if pad.do("GET", "/v1/internal/me", nil, &me); me.Name != "pad" || !me.Guest {
		t.Fatalf("pad: %+v", me)
	}
	var setup api.AuthenticatorSetup
	if code := pad.do("POST", "/v1/internal/apps/ir_web/logins/pad/authenticator", nil, &setup); code != 200 || setup.Secret == "" || !strings.HasPrefix(setup.QR, "data:image/svg+xml") {
		t.Fatalf("bind an authenticator, allowed: %d", code)
	}
	if code := pad.do("POST", "/v1/internal/apps/ir_web/logins/pad/passkeys/options", nil, nil); code != 200 {
		t.Fatalf("bind a passkey, allowed: %d", code)
	}
	// Another's: not even a non-guest's for it.
	l.want(200, "socket", "POST", "/v1/internal/invites", api.NewInvite{Name: "kumo"}, &inv)
	kumo := enter(l, inv.URL)
	for _, p := range []string{"/authenticator", "/passkeys/options"} {
		if code := kumo.do("POST", "/v1/internal/apps/ir_web/logins/pad"+p, nil, nil); code != 403 {
			t.Fatalf("%s, for another: %d", p, code)
		}
	}
	// It may not issue a link for itself.
	if code := pad.do("POST", "/v1/internal/invites", api.NewInvite{Login: "pad"}, nil); code != 403 {
		t.Fatalf("issued by itself: %d", code)
	}
	if code := l.do("agent", "POST", "/v1/internal/invites", api.NewInvite{Login: "pad"}, nil); code != 403 {
		t.Fatalf("issued by an agent: %d", code)
	}

	// The host issues again for it: one more device.
	l.want(200, "socket", "POST", "/v1/internal/invites", api.NewInvite{Login: "pad"}, &inv)
	var devs api.Devices
	l.want(200, "socket", "GET", "/v1/internal/apps/ir_web/logins/pad/devices", nil, &devs)
	if len(devs.Devices) != 1 || len(devs.Links) != 1 {
		t.Fatalf("devices: %+v", devs)
	}
	second := enter(l, inv.URL)
	if second.do("GET", "/v1/internal/apps/ir_web/logins/pad/devices", nil, &devs); len(devs.Devices) != 2 || len(devs.Links) != 0 ||
		!devs.Devices[0].Current && !devs.Devices[1].Current || devs.Devices[0].Via != api.ViaIssue || !devs.Devices[0].Bound {
		t.Fatalf("devices: %+v", devs)
	}
	var first api.DeviceLogin
	for _, d := range devs.Devices {
		if !d.Current {
			first = d
		}
	}

	// The first device's event stream; the second locks it: the stream ends at once.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(l.base, "http", "ws", 1)+"/v1/events", &websocket.DialOptions{
		Host: "ir.example.com", HTTPHeader: http.Header{"Origin": {"https://ir.example.com"}, "Cookie": {webapp.CookieName + "=" + pad.cookie}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ws.Write(ctx, websocket.MessageText, []byte(`{"op":3,"body":{}}`))
	closed := make(chan error, 1)
	go func() {
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				closed <- err
				return
			}
		}
	}()
	if code := second.do("DELETE", "/v1/internal/apps/ir_web/logins/pad/devices/"+first.ID, nil, nil); code != 200 {
		t.Fatalf("lock: %d", code)
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("a locked device's stream left open")
	}
	if code := pad.do("GET", "/v1/internal/me", nil, nil); code != 401 {
		t.Fatalf("a locked device: %d", code)
	}
	// Unlocking a device's renewal: one not a guest or the host, not the login itself.
	if code := second.do("POST", "/v1/internal/apps/ir_web/logins/pad/devices/"+first.ID+"/unlock", nil, nil); code != 403 {
		t.Fatalf("unlock by itself: %d", code)
	}
}
