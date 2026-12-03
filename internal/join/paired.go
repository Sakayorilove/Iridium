package join

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The Iridiums this computer is paired with, for a person's ir here (the chat, internal/cli): each
// one's address and the computer's TOKEN there, the one its executor connects with. Its owner's
// chat speaks there by it, as its owner (docs/gate.md "电脑的 TOKEN").

// fileURL, in a join's state directory, is the Iridium's address (its key is lossy: host-port).
const fileURL = "url"

// Paired is an Iridium this computer is paired with.
type Paired struct {
	Key   string // its name in the join's files: its host (and port)
	URL   string // https://host[:port]
	Token string // the computer's TOKEN there; never shown
}

// keepURL writes the Iridium's address into the join's state directory, for Paired.
func (o *Options) keepURL() {
	p := filepath.Join(o.stateDir(), fileURL)
	if b, err := os.ReadFile(p); err == nil && string(bytes.TrimSpace(b)) == o.URL {
		return
	}
	_ = os.WriteFile(p, []byte(o.URL+"\n"), 0o600)
}

// PairedAt lists the Iridiums paired with under base (BaseDir), by key.
func PairedAt(base string) []Paired {
	es, err := os.ReadDir(filepath.Join(base, "tokens"))
	if err != nil {
		return nil
	}
	var out []Paired
	for _, e := range es {
		key := e.Name()
		if e.IsDir() || strings.HasSuffix(key, ".tmp") || strings.HasPrefix(key, ".") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(base, "tokens", key))
		tok := string(bytes.TrimSpace(b))
		if err != nil || tok == "" {
			continue
		}
		u := ""
		if b, err := os.ReadFile(filepath.Join(base, key, fileURL)); err == nil {
			u = string(bytes.TrimSpace(b))
		}
		if u == "" {
			u = urlOfKey(key)
		}
		out = append(out, Paired{Key: key, URL: u, Token: tok})
	}
	slices.SortFunc(out, func(a, b Paired) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// PairedServers lists the Iridiums this computer is paired with.
func PairedServers() []Paired {
	base, err := BaseDir()
	if err != nil {
		return nil
	}
	return PairedAt(base)
}

// urlOfKey is the address a key was made of, for a join from before it kept its address: a last
// part all digits is the port; https, http for a loopback host (Address).
func urlOfKey(key string) string {
	host := key
	if i := strings.LastIndexByte(key, '-'); i > 0 {
		if n, err := strconv.Atoi(key[i+1:]); err == nil && n > 0 && n < 65536 {
			host = net.JoinHostPort(key[:i], key[i+1:])
		}
	}
	u, err := Address(host)
	if err != nil {
		return "https://" + key
	}
	return u
}

// KeyOf is the key an address (Address's) is kept by.
func KeyOf(address string) string { return (&Options{URL: address}).key() }
