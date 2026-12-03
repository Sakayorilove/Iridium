package cli

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	irjoin "github.com/kumoSleeping/iridium/internal/join"
)

// The chat at a computer paired with an Iridium (docs/gate.md "电脑的 TOKEN"): with no Iridium
// of this computer's own to answer on its socket, or with --server, it talks to one this computer
// is paired with, over HTTPS, by the computer's own TOKEN (its executor's), as the computer's
// owner there. The TOKEN goes to that Iridium only, never shown.

// localServer is --server's name for this computer's own Iridium (its socket).
const localServer = "local"

// chatServer is an Iridium the chat may talk to.
type chatServer struct {
	Name string // as a person reads it: its host, or localServer
	URL  string // https://host[:port]; "": this computer's own, on its socket
	tok  string
}

// Local: this computer's own Iridium.
func (s chatServer) Local() bool { return s.URL == "" }

// chatServers are the Iridiums the chat may talk to, for a picker: this computer's own first when
// its socket answers, then each one this computer is paired with.
func chatServers(e *env) []chatServer {
	var out []chatServer
	if socketAnswers(e.sock) {
		out = append(out, chatServer{Name: localServer})
	}
	for _, p := range irjoin.PairedServers() {
		out = append(out, chatServer{Name: p.Key, URL: p.URL, tok: p.Token})
	}
	return out
}

// socketAnswers: something listens on the socket at path.
func socketAnswers(path string) bool {
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// errServers: several Iridiums, none named (--server); List, for a picker (useServer).
type errServers struct{ List []chatServer }

func (e *errServers) Error() string {
	names := make([]string, len(e.List))
	for i, s := range e.List {
		names[i] = s.Name
	}
	return "this computer is paired with several Iridiums: ir --server <name>, one of " + strings.Join(names, ", ")
}

// chatEnv is the chat's way to an Iridium: the one server names (localServer, a paired one's name
// or address), else this computer's own if its socket answers, else the one it is paired with.
// Several and none named: *errServers.
func chatEnv(server string, e *env) error {
	all := chatServers(e)
	var pick []chatServer
	switch server {
	case "":
		pick = all // more than one: picked in the chat, first
	case localServer:
		return nil // its socket, answering or not (the error says so)
	default:
		pick = matchServer(all, server)
		if len(pick) == 0 {
			return fmt.Errorf("--server %s: this computer is not paired with it (ir join %s)", server, server)
		}
	}
	switch len(pick) {
	case 0:
		return fmt.Errorf("iridium is not running here (no answer on %s), and this computer is paired with none (ir join <address>)", e.sock)
	case 1:
		return e.useServer(pick[0])
	}
	return &errServers{List: pick}
}

// matchServer: those of all arg names, by name or address.
func matchServer(all []chatServer, arg string) []chatServer {
	key := ""
	if u, err := irjoin.Address(arg); err == nil {
		key = irjoin.KeyOf(u)
	}
	var out []chatServer
	for _, s := range all {
		if !s.Local() && (strings.EqualFold(s.Name, arg) || strings.EqualFold(s.URL, strings.TrimRight(arg, "/")) || s.Name == key) {
			out = append(out, s)
		}
	}
	return out
}

// useServer points e at s: this computer's own on its socket as it was, or a paired one over
// HTTPS with the computer's TOKEN.
func (e *env) useServer(s chatServer) error {
	if s.Local() {
		return nil
	}
	base, err := url.Parse(s.URL)
	if err != nil || base.Host == "" {
		return fmt.Errorf("not an address: %q", s.URL)
	}
	e.server = s.URL
	e.hc = &http.Client{
		Transport: &serverTransport{base: base, token: s.tok, rt: http.DefaultTransport},
		// The TOKEN is that Iridium's: no redirect takes it elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return nil
}

// serverTransport sends ir's requests (to http://ir/…, the socket's) to base, with the TOKEN; the
// chat's event stream too (ws://ir/v1/events, dialled through the same client).
type serverTransport struct {
	base  *url.URL
	token string
	rt    http.RoundTripper
}

func (t *serverTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "ir" {
		return nil, errors.New("ir: a request to " + r.URL.Host + " is not this Iridium's")
	}
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host, r.Host = t.base.Scheme, t.base.Host, ""
	r.Header.Set("Authorization", "Bearer "+t.token)
	return t.rt.RoundTrip(r)
}
