package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/kumoSleeping/iridium/internal/folder"
	"github.com/kumoSleeping/iridium/internal/gate"
	"github.com/kumoSleeping/iridium/internal/place"
	"github.com/kumoSleeping/iridium/internal/session"
)

var (
	errNoExecutors  = errors.New("no executors here")
	errNotConnected = errors.New("machine not connected")
)

// folder is the files at app: this computer's for "" (or gate.HostID), a connected computer's
// (its ID or name) through its executor. The one place that tells them apart: another Iridium's,
// over a link, is to be told here too.
func (s *Server) folder(_ context.Context, app string) (folder.Folder, error) {
	if app == "" || app == gate.HostID {
		return folder.Host(s.files), nil
	}
	if s.Remote == nil {
		return nil, errNoExecutors
	}
	mc := s.Remote.Find(app)
	if mc == nil {
		return nil, errNoComputer
	}
	hi, ok := mc.Hello()
	if !ok {
		return nil, errNotConnected
	}
	return folder.Computer(mc, hi), nil
}

// folderAt is the folder at app for the request's caller, one who may use it (usesComputer); it
// has answered when nil.
func (s *Server) folderAt(w http.ResponseWriter, r *http.Request, app string) folder.Folder {
	if err := s.usesComputer(callerOf(r), cmp.Or(app, gate.HostID)); err != nil {
		s.error(w, err)
		return nil
	}
	fold, err := s.folder(r.Context(), app)
	switch {
	case errors.Is(err, errNoExecutors):
		refuse(w, http.StatusUnprocessableEntity, "not_here", err.Error())
	case errors.Is(err, errNoComputer):
		refuse(w, http.StatusUnprocessableEntity, "no_such_app", err.Error())
	case errors.Is(err, errNotConnected):
		fail(w, http.StatusConflict, err.Error())
	case err != nil:
		s.error(w, err)
	}
	return fold
}

// pathAt is p as a whole path at fold (<app>:p too, the app fold's): ~ and ~/… its home, a
// relative one from the caller's session's folder when that is at fold.
func (s *Server) pathAt(c caller, fold folder.Folder, p string) (string, error) {
	if name, path, ok := place.Split(p); ok {
		app := ""
		if !place.IsHost(name) {
			app = name
			if info, ok := s.gate().Find(name); ok {
				app = info.ID
			}
		}
		if app != fold.App() {
			return "", fmt.Errorf("%w: %s is at %s, not here", session.ErrBadRequest, p, name)
		}
		p = path
	}
	p = fold.Native(p)
	if fold.IsAbs(p) {
		return p, nil
	}
	if bm, cwd, ok := s.base(c); ok && bm == fold.App() {
		return fold.Join(cwd, p), nil
	}
	return "", errWhole(p)
}

// folderError answers a Folder's error: a computer's as remoteFileError, this one's as fileError.
func (s *Server) folderError(w http.ResponseWriter, err error) {
	if folder.IsComputer(err) {
		s.remoteFileError(w, err)
		return
	}
	s.fileError(w, err)
}

// readAll is the file at path in fold, read up to a byte past limit.
func readAll(ctx context.Context, fold folder.Folder, path string, limit int64) ([]byte, error) {
	f, err := fold.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}
