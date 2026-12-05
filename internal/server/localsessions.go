package server

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/kumoSleeping/iridium/internal/agent"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/files"
	"github.com/kumoSleeping/iridium/internal/route"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/sessions"
	"github.com/kumoSleeping/iridium/internal/store"
)

// localSessions is this Iridium's own sessions as Sessions: the manager's, and the files their
// records name (the file service's).
type localSessions struct {
	*session.Manager
	s *Server
}

func (l localSessions) File(ctx context.Context, id, ref string) (api.FileRef, []byte, error) {
	fs := l.s.files
	p, err := fs.Lookup(id, ref)
	if err != nil {
		return api.FileRef{}, nil, err
	}
	var info api.FileRef
	if files.IsLink(ref) {
		info, err = fs.LinkInfo(ref)
	} else {
		info, err = fs.Info(p)
	}
	if err != nil {
		return api.FileRef{}, nil, err
	}
	if info.Size > sessions.MaxFile {
		return api.FileRef{}, nil, fmt.Errorf("%w: %s is larger than %d MB", session.ErrBadRequest, info.Name, sessions.MaxFile>>20)
	}
	f, err := os.Open(p)
	if err != nil {
		return api.FileRef{}, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, sessions.MaxFile+1))
	if err != nil {
		return api.FileRef{}, nil, err
	}
	info.Ref = ref
	return info, b, nil
}

var _ sessions.Sessions = localSessions{}

// SendAs gives a session here text for call. A call of another Iridium (call.Ir: a link here
// whose Iridium runs no session of its own here but drives this one) is kept as this Iridium's
// call too (route.Call with its Ir): the turn that takes it is that Iridium's, and its agent's
// ir goes there. Its words are written there, by that Iridium (no channel here is call.Channel).
func (l localSessions) SendAs(ctx context.Context, id, want, text string, call session.Call, steer bool, images ...agent.Image) (string, bool, error) {
	if call.Ir == "" || want == "" {
		return l.Manager.SendAs(ctx, id, want, text, call, steer, images...)
	}
	s := l.s
	// As a channel's call here (deliverAs): its turn's end is not looked at between.
	defer s.chain.lock(id)()
	c, err := s.route.Add(route.Call{Session: id, Input: want, Ir: call.Ir, Channel: call.Channel, Seq: call.Seq})
	if err != nil {
		s.logf("server: %s: keeping the call of %s from %s: %v", id, call.Channel, call.Ir, err)
	}
	input, queued, err := l.Manager.SendAs(ctx, id, want, text, call, steer, images...)
	if err != nil && c.ID != 0 {
		s.route.Drop(c)
	}
	return input, queued, err
}

// Quota is the account session id's agent runs under here: the one of its kind read last.
func (l localSessions) Quota(ctx context.Context, id string, refresh bool) (*api.AgentQuota, error) {
	st, err := l.State(id)
	if err != nil {
		return nil, err
	}
	if refresh {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if err := l.RefreshQuota(ctx, st.Agent); err != nil && ctx.Err() == nil {
			l.s.logf("server: quota of %s: %v", st.Agent, err)
		}
		cancel()
	}
	var out *api.AgentQuota
	for _, q := range l.Manager.Quota().Agents {
		if q.Agent == st.Agent && (out == nil || q.At > out.At) {
			out = &q
		}
	}
	return out, nil
}

// Usage is the tokens used here where session id's agent runs: for one run for another Iridium
// (session.DrivenKey), the turns of the sessions run here for that one and of none else (it
// asks by a session of its own); else those at the computer it runs at.
func (l localSessions) Usage(ctx context.Context, id string, ask sessions.UsageAsk) (api.Usage, error) {
	at, ok := l.Where(id)
	if !ok {
		return api.Usage{}, session.ErrNotFound
	}
	if ask.Days < 1 || ask.Days > maxUsageDays || !slices.Contains([]string{"", "hour", "weekhour"}, ask.By) {
		return api.Usage{}, fmt.Errorf("%w: days is 1 to %d, by hour or weekhour", session.ErrBadRequest, maxUsageDays)
	}
	s := l.s
	var of store.UsageOf
	if whose, _, _ := strings.Cut(s.st.Kept(session.DrivenKey+id), "/"); whose != "" {
		runFor := map[string]bool{}
		of.Sessions = func(x string) bool {
			v, seen := runFor[x]
			if !seen {
				v = strings.HasPrefix(s.st.Kept(session.DrivenKey+x), whose+"/")
				runFor[x] = v
			}
			return v
		}
	} else {
		of.Keep = func(m string) bool { return m == at.Machine }
	}
	return s.usageOf(ask.Days, ask.By, of)
}
