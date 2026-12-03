package executor

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/remote/wire"
)

// The roles of this computer's own Iridium (docs/exec.md iridium.roles; kumo, 2026-12-03): a
// computer joined to an Iridium may run one of its own too, whose roles the Iridium it joined
// starts here as they are, faces and personas with them. Asked of that one at its socket
// (Options.Iridium), as its owner's ir would.

// avatarMax is the largest face given (as an Iridium keeps one); a larger one is left out.
// rolesMax is how much the faces of one answer may come to, within a frame (wire.MaxFrame).
const (
	avatarMax = 2 << 20
	rolesMax  = 6 << 20
)

// iridiumClient speaks to this computer's own Iridium at its socket; nil: none set.
func (e *Executor) iridiumClient() *http.Client {
	if e.o.Iridium == "" {
		return nil
	}
	sock := e.o.Iridium
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
}

// iridiumAnswers: this computer's own Iridium answers for its roles now (the hello says
// wire.CapRoles then).
func (e *Executor) iridiumAnswers() bool {
	hc := e.iridiumClient()
	if hc == nil {
		return false
	}
	if _, err := os.Stat(e.o.Iridium); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := e.localRoles(ctx, hc)
	if err != nil {
		e.o.Logf("executor: this computer's Iridium: %v", err)
	}
	return err == nil
}

// iridiumUp is iridiumAnswers, saying nothing when it does not.
func (e *Executor) iridiumUp() bool {
	hc := e.iridiumClient()
	if hc == nil {
		return false
	}
	if _, err := os.Stat(e.o.Iridium); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := e.localRoles(ctx, hc)
	return err == nil
}

// localRoles are the roles of this computer's own Iridium.
func (e *Executor) localRoles(ctx context.Context, hc *http.Client) ([]api.Role, error) {
	var rs []api.Role
	b, _, err := iridiumGet(ctx, hc, "/v1/internal/roles", 1<<20)
	if err == nil {
		err = json.Unmarshal(b, &rs)
	}
	return rs, err
}

// iridiumRoles answers iridium.roles: the roles of this computer's own Iridium that run here
// (not those kept for another of its computers), id's alone if given, each face as a data: URL.
func (e *Executor) iridiumRoles(ctx context.Context, id string) (wire.RolesReply, error) {
	out := wire.RolesReply{Roles: []wire.Role{}}
	hc := e.iridiumClient()
	if hc == nil {
		return out, &wire.Error{Code: wire.CodeUnsupported, Message: "iridium.roles"}
	}
	rs, err := e.localRoles(ctx, hc)
	if err != nil {
		return out, fmt.Errorf("this computer's Iridium: %w", err)
	}
	total := 0
	for _, r := range rs {
		if r.Machine != "" || (id != "" && r.ID != id) {
			continue
		}
		w := wire.Role{ID: r.ID, Name: r.Name, Agent: string(r.Agent), Model: r.Model, Preset: r.Preset, Persona: r.Persona}
		if strings.HasPrefix(r.Avatar, "/") && total < rolesMax {
			img, ct, err := iridiumGet(ctx, hc, r.Avatar, avatarMax)
			if err != nil {
				e.o.Logf("executor: the face of role %s: %v", r.Name, err)
			} else if len(img) > 0 && total+len(img) <= rolesMax {
				total += len(img)
				w.Avatar = "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(img)
			}
		}
		out.Roles = append(out.Roles, w)
	}
	return out, nil
}

// iridiumGet is GET path of this computer's Iridium: its body (at most max bytes) and its type.
func iridiumGet(ctx context.Context, hc *http.Client, path string, max int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ir"+path, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, "", err
	}
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("%s: %s", path, res.Status)
	}
	if int64(len(b)) > max {
		return nil, "", fmt.Errorf("%s: larger than %d bytes", path, max)
	}
	ct, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	if !strings.HasPrefix(ct, "image/") {
		ct = http.DetectContentType(b)
	}
	return b, strings.TrimSpace(ct), nil
}

// SetRolesLook sets how often a connection that said no roles looks again (tests).
func SetRolesLook(d time.Duration) (undo func()) {
	was := rolesLook
	rolesLook = d
	return func() { rolesLook = was }
}
