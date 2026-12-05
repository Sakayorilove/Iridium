package folder

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/files"
	"github.com/kumoSleeping/iridium/internal/pathsafe"
)

// Host is this computer's files, every path through the files service's guard.
func Host(fs *files.Service) Folder { return host{fs: fs} }

type host struct {
	fs      *files.Service
	browser bool
	scope   []string
}

func (host) App() string { return "" }

func (host) Native(p string) string {
	switch {
	case p == "~" || strings.HasPrefix(p, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return p
		}
		return filepath.Join(home, p[1:])
	case filepath.IsAbs(p):
		return filepath.Clean(p)
	}
	return p
}

func (host) IsAbs(p string) bool          { return filepath.IsAbs(p) }
func (host) Join(dir, name string) string { return filepath.Join(dir, name) }
func (host) Roots() []string              { return nil }
func (host) WriteMax() int64              { return 0 }

func (h host) Browser(scope ...string) Folder {
	return host{fs: h.fs, browser: true, scope: scope}
}

// real is path as the guard (and the browser's rules) let it be used: symlinks resolved.
func (h host) real(path string) (string, error) {
	p, err := h.fs.Guarded(path, h.scope...)
	if err == nil && h.browser {
		err = pathsafe.CheckBrowser(path, p)
	}
	return p, err
}

func (h host) Stat(_ context.Context, path string) (api.DirEntry, error) {
	p, err := h.real(path)
	if err != nil {
		return api.DirEntry{}, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return api.DirEntry{}, err
	}
	return files.Entry(filepath.Base(path), st), nil
}

func (h host) Open(_ context.Context, path string) (File, error) {
	p, err := h.real(path)
	if err != nil {
		return nil, err
	}
	// Stat before opening so a named pipe cannot block, then the open file again.
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, files.ErrNotFile
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	if st, err = f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		if err == nil {
			err = files.ErrNotFile
		}
		return nil, err
	}
	return f, nil
}

func (h host) List(_ context.Context, path string) (api.DirListing, error) {
	if h.browser {
		return h.fs.Browse(path, h.scope...)
	}
	return h.fs.List(path, h.scope...)
}

func (h host) Write(_ context.Context, path string, r io.Reader, size int64) error {
	if h.browser {
		return errReadOnly
	}
	p, err := h.fs.Guarded(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".ir-copy-*")
	if err != nil {
		return err
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	// A computer's file is read best in its pieces: neither side's own small buffer.
	if _, err := io.CopyBuffer(struct{ io.Writer }{tmp}, exactly(r, size), make([]byte, piece(size))); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Link(tmp.Name(), p) // never over a file
}
