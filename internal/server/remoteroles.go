package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kumoSleeping/iridium/internal/agents"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/remote"
	"github.com/kumoSleeping/iridium/internal/remote/wire"
	"github.com/kumoSleeping/iridium/internal/session"
)

// A computer's own roles (docs/exec.md iridium.roles; kumo, 2026-12-03): a computer joined here
// may run an Iridium of its own, with roles of its own. Its executor gives them (wire.CapRoles);
// the + panel lists them for that computer in place of this Iridium's, and one added runs there as
// it says, its name, persona and face brought along (api.NewMember.RemoteRole). As with
// agent.personas, all of it is the computer's: nothing of it is kept here but the copy a session
// takes.

// remoteRolesWait is how long a computer may take to answer; remoteRolesKeep, how long its
// answer is kept for the panel (each start asks again).
const (
	remoteRolesWait = 10 * time.Second
	remoteRolesKeep = 30 * time.Second
)

// remoteRolesSeen is a computer's last answer, by the connection it came on.
type remoteRolesSeen struct {
	hello *wire.Hello
	at    time.Time
	list  []api.Role
}

// remoteRolesCache holds the answers, by machine.
type remoteRolesCache struct {
	mu   sync.Mutex
	seen map[string]remoteRolesSeen
}

// rolesAt is the executor of computer ref (its id or name) that gives its own Iridium's roles:
// connected, said wire.CapRoles, not on this computer (whose roles are this Iridium's). nil if not.
func (s *Server) rolesAt(ref string) *remote.Machine {
	if s.Remote == nil || ref == "" {
		return nil
	}
	m := s.Remote.Find(ref)
	if m == nil || m.IsLocal() || !m.Has(wire.CapRoles) {
		return nil
	}
	return m
}

// computerRolesGet is GET /v1/internal/computers/{id}/roles: the roles of the Iridium computer
// {id} runs, that run there with an agent it offers; none for one that runs none.
func (s *Server) computerRolesGet(w http.ResponseWriter, r *http.Request) {
	out := []api.Role{}
	if m := s.rolesAt(r.PathValue("id")); m != nil {
		out = s.computerRoles(r.Context(), m)
	}
	reply(w, http.StatusOK, out)
}

// computerRoles asks computer m for its roles (kept a while, per connection).
func (s *Server) computerRoles(ctx context.Context, m *remote.Machine) []api.Role {
	hi, _ := m.Hello()
	s.remoteRoles.mu.Lock()
	if v, ok := s.remoteRoles.seen[m.ID()]; ok && v.hello == hi && time.Since(v.at) < remoteRolesKeep {
		s.remoteRoles.mu.Unlock()
		return v.list
	}
	s.remoteRoles.mu.Unlock()
	got, err := s.askRoles(ctx, m, "")
	if err != nil {
		s.logf("server: roles of %s: %v", m.ID(), err)
		return []api.Role{}
	}
	list := make([]api.Role, 0, len(got))
	for _, r := range got {
		list = append(list, remoteRoleOut(m.ID(), r))
	}
	s.remoteRoles.mu.Lock()
	if s.remoteRoles.seen == nil {
		s.remoteRoles.seen = map[string]remoteRolesSeen{}
	}
	s.remoteRoles.seen[m.ID()] = remoteRolesSeen{hello: hi, at: time.Now(), list: list}
	s.remoteRoles.mu.Unlock()
	return list
}

// askRoles asks computer m for its roles (id's alone if given), those that run with an agent it
// offers.
func (s *Server) askRoles(ctx context.Context, m *remote.Machine, id string) ([]wire.Role, error) {
	ctx, cancel := context.WithTimeout(ctx, remoteRolesWait)
	defer cancel()
	var rep wire.RolesReply
	if err := m.Call(ctx, "iridium.roles", wire.RolesParams{ID: id}, &rep); err != nil {
		return nil, err
	}
	var offered []string
	if c := s.computerOf(m.ID()); c != nil {
		for _, a := range c.Agents {
			if !a.Off {
				offered = append(offered, a.Agent)
			}
		}
	}
	out := rep.Roles[:0]
	for _, r := range rep.Roles {
		if r.ID != "" && r.Name != "" && slices.Contains(offered, r.Agent) && (id == "" || r.ID == id) {
			out = append(out, r)
		}
	}
	return out, nil
}

// remoteRoleOut is role r of computer machine as the API gives a role: at that computer, its face
// the data: URL it came with.
func remoteRoleOut(machine string, r wire.Role) api.Role {
	info, _ := agents.Get(api.Agent(r.Agent))
	return api.Role{ID: r.ID, Name: r.Name, Agent: api.Agent(r.Agent), Model: r.Model, Preset: r.Preset, Machine: machine,
		Persona: r.Persona, Avatar: r.Avatar, ModelName: strings.TrimSpace(cmp.Or(info.Name, r.Agent) + " " + r.Model)}
}

// asRemoteRole fills what req leaves unsaid from the role of its computer's own Iridium it names
// (req.RemoteRole), asked of that computer now: its agent, model and preset, its name as the nick,
// its persona and its face. Its effort and mode are req's or the agent's own, as a role's.
func (s *Server) asRemoteRole(ctx context.Context, req *api.NewSession) error {
	if req.RemoteRole == "" {
		return nil
	}
	if req.Role != "" {
		return fmt.Errorf("%w: role or remoteRole, not both", session.ErrBadRequest)
	}
	m := s.rolesAt(req.Machine)
	if m == nil {
		return fmt.Errorf("%w: remoteRole: %q is no computer connected that runs an Iridium of its own", session.ErrBadRequest, req.Machine)
	}
	got, err := s.askRoles(ctx, m, req.RemoteRole)
	if err != nil {
		return fmt.Errorf("roles of %s: %w", req.Machine, err)
	}
	if len(got) == 0 {
		return fmt.Errorf("%w: no role %q at %s (GET internal/computers/%s/roles)", session.ErrBadRequest, req.RemoteRole, req.Machine, req.Machine)
	}
	role := got[0]
	if req.Agent != "" && string(req.Agent) != role.Agent {
		return fmt.Errorf("%w: role %s is %s, not %s", session.ErrBadRequest, role.Name, role.Agent, req.Agent)
	}
	req.Agent = api.Agent(role.Agent)
	req.Model, req.Preset = cmp.Or(req.Model, role.Model), cmp.Or(req.Preset, role.Preset)
	req.Nick = cmp.Or(req.Nick, role.Name)
	req.Persona, req.Avatar = cmp.Or(req.Persona, role.Persona), cmp.Or(req.Avatar, role.Avatar)
	return nil
}
