package server

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/files"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/sessions"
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
