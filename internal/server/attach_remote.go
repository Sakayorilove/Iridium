package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kumoSleeping/iridium/internal/remote"
	"github.com/kumoSleeping/iridium/internal/remote/wire"
)

// An attachment for an agent at another computer (kumo, 2026-12-03, #623): the file is here, in
// its folder's .iridium/uploads; a path here is nothing to an agent there. Given to one there, each
// "[附件] `path`" line of a file here is copied first to that computer's scratch folder
// (~/Iridium/uploads/<channel>/, places.go scratchAt) and the line names it there: the agent opens
// it as any file of its own. Copied once per computer (farCopies). One that cannot be (the
// computer gone, too large) keeps its path here, a line under it saying how to bring it (ir cp).

// farAttachMax is the largest attachment copied ahead to an agent at another computer.
const farAttachMax = 64 << 20

// farCopies are attachments copied to other computers: by computer, path here, size and time,
// where they are there.
type farCopies struct {
	mu   sync.Mutex
	done map[string]string
}

func (f *farCopies) get(k string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.done[k]
	return p, ok
}

func (f *farCopies) put(k, p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.done == nil {
		f.done = map[string]string{}
	}
	f.done[k] = p
}

// farAttachments is text as session id is given it, of channel ch: at another computer, its
// attachments there (above); here, as it is.
func (s *Server) farAttachments(ctx context.Context, id, ch, text string) string {
	if !strings.Contains(text, "`") || s.m == nil {
		return text
	}
	machine, ok := s.m.MachineOf(id)
	if !ok || machine == "" {
		return text
	}
	return s.attachmentsAt(ctx, machine, ch, text)
}

// attachmentsAt is text with its attachments here copied to machine, named there (above).
func (s *Server) attachmentsAt(ctx context.Context, machine, ch, text string) string {
	lines := strings.Split(text, "\n")
	changed := false
	for i, l := range lines {
		m := fileLine.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || !strings.HasPrefix(strings.TrimSpace(l), "[附件]") {
			continue
		}
		here := m[1]
		st, err := os.Stat(here)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		there, err := s.copyThere(ctx, machine, ch, here, st)
		if err != nil {
			lines[i] = l + "\n（这个文件在主机上，没能拷到这台电脑：用 `ir cp host:" + here + " .` 拷过来）"
		} else {
			lines[i] = "[附件] `" + there + "`"
		}
		changed = true
	}
	if !changed {
		return text
	}
	return strings.Join(lines, "\n")
}

// copyThere copies file here (st its stat) to machine's ~/Iridium/uploads/<ch>/, once; where it is
// there. A name there already of another file: the name with -2, -3… before its extension.
func (s *Server) copyThere(ctx context.Context, machine, ch, here string, st os.FileInfo) (string, error) {
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%d", machine, here, st.Size(), st.ModTime().UnixNano())
	if p, ok := s.farCopied.get(key); ok {
		return p, nil
	}
	if st.Size() > farAttachMax {
		return "", fmt.Errorf("%d bytes: ahead at most %d", st.Size(), farAttachMax)
	}
	if s.Remote == nil {
		return "", fmt.Errorf("no executors here")
	}
	mc := s.Remote.Find(machine)
	if mc == nil {
		return "", fmt.Errorf("no such computer %s", machine)
	}
	hi, ok := mc.Hello()
	if !ok {
		return "", fmt.Errorf("%s not connected", machine)
	}
	if !mc.Has(wire.CapWritePart) && st.Size() > remoteWriteMax {
		return "", fmt.Errorf("%d bytes: to %s at most %d", st.Size(), machine, remoteWriteMax)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	scratch, err := s.scratchAt(ctx, machine)
	if err != nil {
		return "", err
	}
	sep := hi.Sep
	dir := scratch
	for _, d := range []string{"uploads", safeDir(ch)} {
		dir = remote.Join(sep, dir, d)
		if err := mc.Mkdir(ctx, dir); err != nil && !wire.IsCode(err, wire.CodeExists) {
			return "", err
		}
	}
	name := filepath.Base(here)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	var to string
	for n := 1; ; n++ {
		if n > 50 {
			return "", fmt.Errorf("no free name for %s in %s", name, dir)
		}
		to = remote.Join(sep, dir, name)
		if n > 1 {
			to = remote.Join(sep, dir, fmt.Sprintf("%s-%d%s", stem, n, ext))
		}
		ts, err := mc.Stat(ctx, to)
		if wire.IsCode(err, wire.CodeNotFound) {
			break
		}
		if err != nil {
			return "", err
		}
		// The same file copied before (a restart since): it as it is.
		if ts.Type == "file" && ts.Size == st.Size() {
			s.farCopied.put(key, to)
			return to, nil
		}
	}
	if _, err := copyPieces(ctx, side{path: here}, side{mc: mc, sep: sep, path: to}, st.Size(), func(int64) {}, nil); err != nil {
		return "", err
	}
	s.farCopied.put(key, to)
	return to, nil
}

// safeDir is a channel's ID as a folder's name: what a path may not hold put aside.
func safeDir(id string) string {
	id = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return '_'
		}
		return r
	}, id)
	if id == "" || id == "." || id == ".." {
		return "_"
	}
	return id
}
