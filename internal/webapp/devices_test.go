package webapp

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/gate"
)

// device is a browser's key as its page keeps it (WebCrypto, not extractable): here the private
// half in the test alone.
type device struct {
	key *ecdsa.PrivateKey
	pub string // PKIX, base64url
	id  string // its login's ID, once logged in
}

func newDevice(t *testing.T) *device {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return &device{key: k, pub: base64.RawURLEncoding.EncodeToString(der)}
}

// sign is the signature WebCrypto gives (r‖s, 32 bytes each) of msg.
func (d *device) sign(t *testing.T, msg []byte) string {
	t.Helper()
	h := sha256.Sum256(msg)
	r, s, err := ecdsa.Sign(rand.Reader, d.key, h[:])
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, 64)
	r.FillBytes(out[:32])
	s.FillBytes(out[32:])
	return base64.RawURLEncoding.EncodeToString(out)
}

// challenge asks a nonce for d.
func (h *harness) challenge(d *device) string {
	h.t.Helper()
	w := h.do(req{method: "POST", path: "/_ir/api/device/challenge", body: challengeRequest{Device: d.id}, noCookie: true})
	wantStatus(h.t, w, http.StatusOK)
	return decode[map[string]string](h.t, w)["nonce"]
}

// renew is the page getting its next cookie (or, code given, renewing an expired login) by d's
// key, no cookie sent.
func (h *harness) renew(d *device, code string) *httptest.ResponseRecorder {
	h.t.Helper()
	n := h.challenge(d)
	return h.do(req{method: "POST", path: "/_ir/api/device/renew", noCookie: true,
		body: renewRequest{Device: d.id, Nonce: n, Signature: d.sign(h.t, proofMessage(testOrigin, d.id, n)), Code: code}})
}

// sessionID is the device's login cookie names now.
func (h *harness) sessionID(cookie string) string {
	h.w.mu.Lock()
	defer h.w.mu.Unlock()
	return h.w.st.byHash[gate.HashSecret(cookie)]
}

// A device's key: its cookie is renewed by proof alone; a copied cookie dies with its time and
// cannot be renewed; signatures are one use and for this device and origin only; 锁定 ends it
// all at once; the key holds across a restart.
func TestDeviceKey(t *testing.T) {
	h := newHarness(t, testOrigin)
	wantStatus(t, h.join(nil, h.setupToken(), ptr("kumo")), http.StatusOK)
	d := h.dev
	me, _ := h.whoami()
	copied := h.cookie // taken out of the browser by an extension

	// The page renews ahead: a new cookie; the copied one still till its own end, then not.
	h.clock.Advance(CookieTTL / 2)
	wantStatus(t, h.renew(d, ""), http.StatusOK)
	fresh := h.cookie
	if fresh == copied {
		t.Fatal("the same cookie again")
	}
	h.cookie = copied
	if _, code := h.whoami(); code != http.StatusOK {
		t.Fatalf("the cookie before, in its time: %d", code)
	}
	h.clock.Advance(CookieTTL/2 + time.Second)
	if _, code := h.whoami(); code != http.StatusUnauthorized {
		t.Fatalf("a copied cookie past its time: %d", code)
	}
	// Who has the cookie alone renews nothing: another key's signature, none, a replay.
	thief := newDevice(t)
	thief.id = d.id
	wantStatus(t, h.renew(thief, ""), http.StatusForbidden)
	n := h.challenge(d)
	sig := d.sign(t, proofMessage(testOrigin, d.id, n))
	good := renewRequest{Device: d.id, Nonce: n, Signature: sig}
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/device/renew", noCookie: true, body: good}), http.StatusOK)
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/device/renew", noCookie: true, body: good}), http.StatusForbidden) // replayed
	n = h.challenge(d)
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/device/renew", noCookie: true,
		body: renewRequest{Device: d.id, Nonce: n, Signature: d.sign(t, proofMessage("https://evil.test", d.id, n))}}), http.StatusForbidden)
	n = h.challenge(d)
	h.clock.Advance(challengeTTL)
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/device/renew", noCookie: true,
		body: renewRequest{Device: d.id, Nonce: n, Signature: d.sign(t, proofMessage(testOrigin, d.id, n))}}), http.StatusForbidden) // stale

	// Across a restart: the cookie stands, and the key renews.
	wantStatus(t, h.renew(d, ""), http.StatusOK)
	h.open(testOrigin)
	if got, code := h.whoami(); code != http.StatusOK || got.ID != me.ID {
		t.Fatalf("after a restart: %d", code)
	}
	h.clock.Advance(CookieTTL)
	wantStatus(t, h.renew(d, ""), http.StatusOK)

	// 锁定: its open stream ends now, its cookie is refused, its key renews nothing.
	r := httptest.NewRequest("GET", "/v1/internal/events", nil)
	r.Host = "ir.example.com"
	r.AddCookie(&http.Cookie{Name: CookieName, Value: h.cookie})
	streaming, ended := make(chan struct{}), make(chan struct{})
	go h.chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(streaming)
		<-r.Context().Done()
		close(ended)
	})).ServeHTTP(httptest.NewRecorder(), r)
	<-streaming
	if err := h.w.LockDevice(me.ID, d.id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("a locked device's stream left open")
	}
	if _, code := h.whoami(); code != http.StatusUnauthorized {
		t.Fatalf("a locked device's cookie: %d", code)
	}
	wantStatus(t, h.renew(d, ""), http.StatusForbidden)
	if err := h.w.LockDevice(me.ID, d.id); err != ErrNoDevice {
		t.Fatalf("locked twice: %v", err)
	}
	h.noSecretsLogged()
}

// 续期: on the same device, its 180 days over, the authenticator's code renews it; never another
// device; ten wrong codes lock that for an hour, or till one unlocks it.
func TestRenewWithAuthenticator(t *testing.T) {
	h := newHarness(t, testOrigin)
	wantStatus(t, h.join(nil, h.setupToken(), ptr("kumo")), http.StatusOK)
	d := h.dev
	me, _ := h.whoami()

	text, uri, err := h.w.BeginTOTP(me.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.secrets = append(h.secrets, text)
	secret, _ := totpEncoding.DecodeString(text)
	if !strings.Contains(uri, "secret="+text) {
		t.Fatalf("uri %s", uri)
	}
	if err := h.w.ConfirmTOTP(me.ID, "000000"); err != ErrBadCode && totpCode(secret, totpStep(h.clock.Now())) != "000000" {
		t.Fatalf("a wrong code: %v", err)
	}
	if err := h.w.ConfirmTOTP(me.ID, totpCode(secret, totpStep(h.clock.Now()))); err != nil {
		t.Fatal(err)
	}
	if on, _ := h.w.Authenticator(me.ID); !on {
		t.Fatal("not bound")
	}
	// Not in the clear in the store, nor in the log.
	data, _ := os.ReadFile(filepath.Join(h.dir, "state", "web.json"))
	if bytes.Contains(data, secret) || bytes.Contains(data, []byte(text)) || strings.Contains(h.logs.String(), text) {
		t.Fatal("the authenticator's secret is stored or logged in the clear")
	}

	h.clock.Advance(SessionTTL + time.Minute)
	code := func() string { return totpCode(secret, totpStep(h.clock.Now())) }
	w := h.renew(d, "")
	if r := decode[renewReply](t, w); w.Code != http.StatusForbidden || r.Code != "expired" || !r.Renew || r.Name != "kumo" {
		t.Fatalf("expired: %d %+v", w.Code, r)
	}
	// Another device (another key), with the code: nothing; the authenticator logs in no device by itself.
	thief := newDevice(t)
	thief.id = d.id
	wantStatus(t, h.renew(thief, code()), http.StatusForbidden)

	// Wrong codes: locked at the tenth, for an hour.
	for i := 1; i <= maxRenewFails; i++ {
		r := decode[renewReply](t, h.renew(d, "000001"))
		if (i == maxRenewFails) != r.Locked {
			t.Fatalf("wrong code %d: %+v", i, r)
		}
	}
	if !h.w.RenewLocked(me.ID) {
		t.Fatal("not locked")
	}
	if r := decode[renewReply](t, h.renew(d, code())); r.OK || !r.Locked {
		t.Fatalf("locked, the right code: %+v", r)
	}
	// One not a guest unlocks it before its hour.
	if err := h.w.UnlockRenewal(me.ID, d.id); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(totpPeriod * time.Second)
	c := code()
	wantStatus(t, h.renew(d, c), http.StatusOK)
	if got, code := h.whoami(); code != http.StatusOK || got.ID != me.ID {
		t.Fatalf("renewed: %d", code)
	}
	list := h.w.Devices(me.ID, "")
	if len(list) != 1 || list[0].Via != ViaRenew || list[0].Expired || !list[0].ExpiresAt.Equal(h.clock.Now().Add(SessionTTL)) {
		t.Fatalf("devices: %+v", list)
	}
	// The same code is not accepted twice, though for another device of the login.
	h.cookie = ""
	link, _ := h.w.IssueLink(me.ID)
	wantStatus(t, h.join(nil, tokenOf(t, link.URL), nil), http.StatusOK)
	other := h.dev
	h.clock.Advance(SessionTTL + time.Minute)
	c = code()
	wantStatus(t, h.renew(d, c), http.StatusOK)
	if r := decode[renewReply](t, h.renew(other, c)); r.OK || r.Code != "bad_code" {
		t.Fatalf("a code again: %+v", r)
	}
	h.clock.Advance(totpPeriod * time.Second)
	wantStatus(t, h.renew(other, code()), http.StatusOK)
	h.clock.Advance(SessionTTL + time.Minute)
	// An hour's lock passes by itself.
	for i := 0; i < maxRenewFails; i++ {
		h.renew(d, "000001")
	}
	h.clock.Advance(renewLock)
	h.w.tries = limiter{m: map[string]*tries{}} // the client's own count, apart from the device's
	wantStatus(t, h.renew(d, code()), http.StatusOK)
	h.noSecretsLogged()
}

// A device logged in before device keys keeps its long cookie till its page binds a key: then
// short cookies, 180 days from then, the long one good no more. Nobody is logged out by the change.
func TestLegacyBindsKey(t *testing.T) {
	h := newHarness(t, testOrigin)
	wantStatus(t, h.join(nil, h.setupToken(), ptr("kumo")), http.StatusOK)
	me, _ := h.whoami()
	old := gate.NewSecret()
	h.secrets = append(h.secrets, old)
	now := h.clock.Now()
	// Its ID as store migration 53 gave it.
	h.store.Apply(Change{Sessions: []Session{{ID: "h" + gate.HashSecret(old)[:9], Hash: gate.HashSecret(old), Login: me.ID, CreatedAt: now.Add(-100 * 24 * time.Hour),
		LastSeenAt: now, ExpiresAt: now.Add(80 * 24 * time.Hour)}}})
	h.open(testOrigin)
	h.cookie = old
	s := decode[sessionReply](t, h.do(req{path: "/_ir/api/session"}))
	if !s.Authenticated || s.Device == nil || !s.Device.Legacy || s.Device.Bound {
		t.Fatalf("a device from before: %+v %+v", s, s.Device)
	}
	h.clock.Advance(40 * 24 * time.Hour) // its own long life, not the new one
	if _, code := h.whoami(); code != http.StatusOK {
		t.Fatalf("a device from before, in its time: %d", code)
	}
	d := newDevice(t)
	w := h.do(req{method: "POST", path: "/_ir/api/device/bind", body: bindKeyRequest{Key: d.pub}})
	wantStatus(t, w, http.StatusOK)
	d.id = decode[renewReply](t, w).Device
	if h.cookie == old {
		t.Fatal("no new cookie")
	}
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/device/bind", body: bindKeyRequest{Key: newDevice(t).pub}}), http.StatusConflict)
	bound := h.cookie
	h.cookie = old
	if _, code := h.whoami(); code != http.StatusUnauthorized {
		t.Fatalf("the long cookie after binding: %d", code)
	}
	h.cookie = bound
	h.clock.Advance(CookieTTL)
	wantStatus(t, h.renew(d, ""), http.StatusOK)
	list := h.w.Devices(me.ID, h.sessionID(h.cookie))
	i := slices.IndexFunc(list, func(x DeviceInfo) bool { return x.Current })
	if i < 0 || !list[i].Bound || list[i].Legacy || !list[i].ExpiresAt.Equal(h.clock.Now().Add(SessionTTL-CookieTTL)) {
		t.Fatalf("devices: %+v", list)
	}
	// A device logged in without a key (未绑定) may not bind one later: its cookie is all it has.
	h.cookie = ""
	link, _ := h.w.IssueLink(me.ID)
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/join/enter", body: joinRequest{Token: tokenOf(t, link.URL)}}), http.StatusOK)
	wantStatus(t, h.do(req{method: "POST", path: "/_ir/api/device/bind", body: bindKeyRequest{Key: newDevice(t).pub}}), http.StatusConflict)
}
