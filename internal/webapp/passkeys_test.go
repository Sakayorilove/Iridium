package webapp

import (
	"errors"
	"net/http"
	"testing"
)

const (
	uaIPhone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
	uaWindows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0"
)

// 签发 again for a login there: the browser that opens it is that login; each browser binds its
// own passkey, on its own device.
func TestIssueAgainAndPasskeys(t *testing.T) {
	h := newHarness(t, testOrigin)
	phone := &authenticator{t: t, origin: testOrigin}
	pc := &authenticator{t: t, origin: testOrigin}

	h.ua = uaIPhone
	wantStatus(t, h.join(phone, h.setupToken(), ptr("kumo")), http.StatusOK)
	me, _ := h.whoami()
	login, onPhone := me.ID, h.cookie

	link, err := h.w.IssueLink(login)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, link.URL)
	h.secrets = append(h.secrets, token)
	if inv := h.w.Invites(); len(inv) != 0 {
		t.Fatalf("a login's link listed as an invite: %+v", inv)
	}
	if l := h.w.IssuedLinks(login); len(l) != 1 || l[0].ID != link.ID {
		t.Fatalf("issued links: %+v", l)
	}

	// Another browser opens it: no name to choose, the login's; no passkey needed.
	h.cookie, h.ua = "", uaWindows
	reply := decode[joinReply](t, h.do(req{method: "POST", path: "/_ir/api/join/check", body: joinRequest{Token: token}}))
	if !reply.Add || reply.Name != "kumo" {
		t.Fatalf("check of a login's link: %+v", reply)
	}
	wantStatus(t, h.join(pc, token, nil), http.StatusOK)
	onPC := h.cookie
	if me, _ := h.whoami(); me.ID != login {
		t.Fatalf("the new device is %q, want %q", me.ID, login)
	}
	if n := len(h.g.Access().Endpoints); n != 1 { // kumo alone
		t.Fatalf("endpoints: %d", n)
	}
	if p, n := h.w.Counts(login); p != 2 || n != 2 {
		t.Fatalf("passkeys %d, devices %d", p, n)
	}
	if l := h.w.IssuedLinks(login); len(l) != 0 {
		t.Fatalf("link not used up: %+v", l)
	}
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/join/check", body: joinRequest{Token: token}}), http.StatusForbidden)

	// A passkey bound on the pc, logged in with: on its device.
	h.cookie = ""
	wantStatus(t, h.login(pc, pc.creds[0]), http.StatusOK)
	byPC := h.cookie
	if d := h.w.SessionDevice(h.sessionID(byPC)); d != DeviceComputer {
		t.Fatalf("pc's device %q", d)
	}
	h.cookie = ""
	h.ua = uaIPhone
	wantStatus(t, h.login(phone, phone.creds[0]), http.StatusOK)
	byPhone := h.cookie
	if d := h.w.SessionDevice(h.sessionID(byPhone)); d != DevicePhone {
		t.Fatalf("phone's device %q", d)
	}
	h.clock.Advance(2 * touchEvery)
	h.whoami()
	if d := h.w.LoginDevice(login); d != DevicePhone {
		t.Fatalf("login's device %q, want the phone's", d)
	}

	list := h.w.Passkeys(login, h.sessionID(byPC))
	if len(list) != 2 || list[0].Current || !list[1].Current || !list[1].Auto || list[1].Name != "Windows · Edge" {
		t.Fatalf("passkeys: %+v", list)
	}
	pcKey := list[1].ID

	// Set by hand: a laptop, wherever it is used.
	if err := h.w.SetPasskeyDevice(login, pcKey, DeviceLaptop); err != nil {
		t.Fatal(err)
	}
	if d := h.w.SessionDevice(h.sessionID(byPC)); d != DeviceLaptop {
		t.Fatalf("pc's device %q after set", d)
	}
	if err := h.w.SetPasskeyDevice(login, pcKey, "tablet"); !errors.Is(err, ErrBadDevice) {
		t.Fatalf("bad device: %v", err)
	}

	// Removing the pc's passkey logs out the device logged in with it, not the others.
	if err := h.w.RemovePasskey(login, pcKey); err != nil {
		t.Fatal(err)
	}
	for c, want := range map[string]int{byPC: http.StatusUnauthorized, onPC: http.StatusOK, onPhone: http.StatusOK} {
		h.cookie = c
		if _, code := h.whoami(); code != want {
			t.Fatalf("after the pc's passkey went: %d, want %d", code, want)
		}
	}
	h.cookie = ""
	wantStatus(t, h.login(pc, pc.creds[0]), http.StatusForbidden)
	// Passkeys are optional: the last one goes too.
	if err := h.w.RemovePasskey(login, list[0].ID); err != nil {
		t.Fatalf("last passkey: %v", err)
	}

	// The login gone, its links go too.
	if _, err := h.w.IssueLink(login); err != nil {
		t.Fatal(err)
	}
	h.w.Forget(login)
	if l := h.w.IssuedLinks(login); len(l) != 0 {
		t.Fatalf("links of a login gone: %+v", l)
	}
	h.noSecretsLogged()
}

func TestPlatformOf(t *testing.T) {
	for ua, want := range map[string]string{
		uaIPhone:  "iPhone · Safari",
		uaWindows: "Windows · Edge",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36": "Mac · Chrome",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36":          "Android · Chrome",
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                "Linux · Firefox",
		"curl/8.5.0": "",
	} {
		if got := platformOf(ua); got != want {
			t.Errorf("platformOf(%q) = %q, want %q", ua, got, want)
		}
	}
	if deviceOfPlatform("Android · Chrome") != DevicePhone || deviceOfPlatform("Mac · Safari") != DeviceComputer {
		t.Fatal("deviceOfPlatform")
	}
}
