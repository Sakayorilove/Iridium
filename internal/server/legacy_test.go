package server

import (
	"net/http"
	"strings"
	"testing"
)

// Every 0.1 path is no route, the three kept till v0.2.108 (pair, exec, cli) too, over TCP and the
// socket alike.
func TestLegacyPaths(t *testing.T) {
	t.Parallel()
	l := start(t)
	for _, p := range [][2]string{{"POST", "/api/pair"}, {"GET", "/api/pair/nope"}, {"GET", "/api/exec"}, {"POST", "/api/cli"}} {
		var raw string
		if code := l.do("web", p[0], p[1], nil, &raw); code != http.StatusNotFound || strings.Contains(raw, "<html") {
			t.Errorf("%s %s: %d, want 404", p[0], p[1], code)
		}
	}
	// The catalogue went with 新建应用, and extensions was never a name here: no route.
	for _, path := range []string{"/v1/internal/catalogue", "/v1/internal/extensions"} {
		if code := l.do("web", "GET", path, nil, nil); code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, code)
		}
	}
	for _, as := range []string{"web", "socket"} {
		for _, path := range []string{"/api/sessions", "/api/me", "/api"} {
			var raw string
			if code := l.do(as, "GET", path, nil, &raw); code != 404 || strings.Contains(raw, "<html") {
				t.Errorf("GET %s as %s: %d %.80s, want 404", path, as, code, raw)
			}
		}
	}
	if code := l.sat("web", "channel.list", nil, nil); code != http.StatusOK {
		t.Errorf("channel.list: %d", code)
	}
}
