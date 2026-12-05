package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/files"
	"github.com/kumoSleeping/iridium/internal/folder"
	"github.com/kumoSleeping/iridium/internal/remote/wire"
)

func (s *Server) remoteFileError(w http.ResponseWriter, err error) {
	switch {
	case wire.IsCode(err, wire.CodeNotFound):
		refuse(w, http.StatusUnprocessableEntity, "no_such_path", err.Error())
	case wire.IsCode(err, wire.CodeDenied):
		refuse(w, http.StatusForbidden, "denied", err.Error())
	case errors.Is(err, wire.ErrOffline):
		fail(w, http.StatusConflict, err.Error())
	default:
		fail(w, http.StatusBadGateway, err.Error())
	}
}

// copyEnd is one end of a copy across machines: the folder at its place, the path there.
type copyEnd struct {
	fold folder.Folder
	path string
}

// copyAcross is POST /v1/internal/files/copy with a side at another machine: the file read in
// pieces, written beside its place and put there whole (Folder.Write), here or there; never over
// a file; to may be a directory, which takes from's name. The same lines as copyFile.
func (s *Server) copyAcross(w http.ResponseWriter, r *http.Request, req api.Copy) {
	ctx := r.Context()
	var from, to copyEnd
	for _, sd := range []struct {
		machine, path string
		end           *copyEnd
	}{{req.FromMachine, req.From, &from}, {req.ToMachine, req.To, &to}} {
		fold := s.folderAt(w, r, sd.machine)
		if fold == nil {
			return
		}
		if !fold.IsAbs(sd.path) {
			fail(w, http.StatusBadRequest, "a path there is a whole path: "+sd.path)
			return
		}
		*sd.end = copyEnd{fold, sd.path}
	}
	// The source: a file.
	src, err := from.fold.Stat(ctx, from.path)
	if err == nil && src.Type != "file" {
		err = fmt.Errorf("%w: %s (directories come later)", files.ErrNotFile, from.path)
	}
	if err != nil {
		s.folderError(w, err)
		return
	}
	size := src.Size
	if most := to.fold.WriteMax(); most > 0 && size > most {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("%d bytes: to another machine at most %d for now", size, most))
		return
	}
	// The target: a new file, in a folder that is there (a folder given takes the source's name).
	if st, err := to.fold.Stat(ctx, to.path); err == nil && st.Type == "dir" {
		to.path = to.fold.Join(to.path, src.Name)
	}
	if _, err := to.fold.Stat(ctx, to.path); err == nil {
		fail(w, http.StatusConflict, "there already: "+to.path)
		return
	} else if !folder.IsNotExist(err) {
		s.folderError(w, err)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	res, err := copyPieces(ctx, from, to, size, func(done int64) {
		_ = enc.Encode(api.CopyProgress{Done: done, Size: size})
		_ = rc.Flush()
	}, s.copyPiece)
	if err != nil {
		res = api.CopyProgress{Error: err.Error()}
	}
	_ = enc.Encode(res)
}

// copyPieces writes size bytes of from to to (Folder.Write: in wire.MaxRead pieces), telling
// progress at most four times a second; the last line's path, size and sha256. piece, when set,
// is told each piece read (tests).
func copyPieces(ctx context.Context, from, to copyEnd, size int64, progress, piece func(int64)) (api.CopyProgress, error) {
	f, err := from.fold.Open(ctx, from.path)
	if err != nil {
		return api.CopyProgress{}, err
	}
	defer f.Close()
	src := &copyReader{r: f, h: sha256.New(), last: time.Now(), progress: progress, piece: piece}
	if err := to.fold.Write(ctx, to.path, src, size); err != nil {
		return api.CopyProgress{}, err
	}
	return api.CopyProgress{Done: src.done, Size: src.done, Path: to.path, Sha256: hex.EncodeToString(src.h.Sum(nil))}, nil
}

// copyReader is a copy's source as it is read: its sha256 and how far it is.
type copyReader struct {
	r               io.Reader
	h               hash.Hash
	done            int64
	last            time.Time
	progress, piece func(int64)
}

func (c *copyReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.h.Write(p[:n])
		c.done += int64(n)
		if c.piece != nil {
			c.piece(c.done)
		}
		if time.Since(c.last) >= 250*time.Millisecond {
			c.progress(c.done)
			c.last = time.Now()
		}
	}
	return n, err
}
