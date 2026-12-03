package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/config"
	"github.com/kumoSleeping/iridium/internal/remote"
	"github.com/kumoSleeping/iridium/internal/remote/executor"
	"github.com/kumoSleeping/iridium/internal/remote/wire"
)

// acrossRig is a server with one executor joined as "pc" (old: one from before fs.write.part),
// and copyLast, a copy's status and its last line.
func acrossRig(t *testing.T, old bool, ready func(*Server)) (l *live, there string, copyLast func(api.Copy) (int, api.CopyProgress), copyCtx func(context.Context, api.Copy) (int, api.CopyProgress)) {
	t.Helper()
	hub := &remote.Hub{}
	l = startWith(t, func(s *Server, _ config.Config, _ string) {
		s.Remote = hub
		s.WatchMachines()
		if ready != nil {
			ready(s)
		}
	})
	tok := l.newApp("pc")
	there = t.TempDir()
	exe, err := executor.New(executor.Options{URL: "ws" + strings.TrimPrefix(l.base, "http") + "/v1/internal/exec", Token: tok.Token, State: filepath.Join(there, "state"), Home: filepath.Join(there, "home"), Logf: t.Logf, NoWritePart: old})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = exe.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done; exe.Close() })
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, ok := hub.Machine(tok.App.ID).Hello(); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no executor")
		}
	}
	copyCtx = func(ctx context.Context, req api.Copy) (int, api.CopyProgress) {
		t.Helper()
		b, _ := json.Marshal(req)
		r, _ := http.NewRequestWithContext(ctx, "POST", "http://ir/v1/internal/files/copy", bytes.NewReader(b))
		resp, err := l.sock.Do(r)
		if err != nil {
			return 0, api.CopyProgress{Error: err.Error()}
		}
		defer resp.Body.Close()
		var last api.CopyProgress
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			json.Unmarshal(sc.Bytes(), &last)
		}
		return resp.StatusCode, last
	}
	copyLast = func(req api.Copy) (int, api.CopyProgress) { return copyCtx(context.Background(), req) }
	return
}

// ir cp and files with machine:path (the socket's), at an executor from before fs.write.part: a
// file from here to a machine's folder, back, a folder listed there; not over a file, not more
// than remoteWriteMax to a machine.
func TestCopyAcrossMachines(t *testing.T) {
	t.Parallel()
	l, there, copyLast, _ := acrossRig(t, true, nil)
	src := filepath.Join(l.work, "a.txt")
	os.WriteFile(src, []byte("hello there"), 0o600)
	box := filepath.Join(there, "box")
	os.MkdirAll(box, 0o700)

	// Here to a folder there: it takes the name.
	if code, res := copyLast(api.Copy{From: src, To: box, ToMachine: "pc"}); code != 200 || res.Error != "" || res.Path != filepath.Join(box, "a.txt") || res.Size != 11 {
		t.Fatalf("to pc: %d %+v", code, res)
	}
	if b, _ := os.ReadFile(filepath.Join(box, "a.txt")); string(b) != "hello there" {
		t.Errorf("there: %q", b)
	}
	// Not over a file.
	if code, _ := copyLast(api.Copy{From: src, To: box, ToMachine: "pc"}); code != http.StatusConflict {
		t.Errorf("over a file there: %d", code)
	}
	// Back here.
	back := filepath.Join(l.work, "back.txt")
	if code, res := copyLast(api.Copy{From: filepath.Join(box, "a.txt"), FromMachine: "pc", To: back}); code != 200 || res.Error != "" || res.Path != back {
		t.Fatalf("from pc: %d %+v", code, res)
	}
	if b, _ := os.ReadFile(back); string(b) != "hello there" {
		t.Errorf("here: %q", b)
	}
	// Too large for a machine that takes no pieces.
	big := filepath.Join(l.work, "big")
	os.WriteFile(big, make([]byte, remoteWriteMax+1), 0o600)
	if code, _ := copyLast(api.Copy{From: big, To: box, ToMachine: "pc"}); code != http.StatusRequestEntityTooLarge {
		t.Errorf("too large: %d", code)
	}
	// A folder there.
	var lst api.DirListing
	l.want(200, "socket", "GET", "/v1/internal/files?machine=pc&path="+box, nil, &lst)
	if len(lst.Entries) != 1 || lst.Entries[0].Name != "a.txt" || lst.Entries[0].Size != 11 {
		t.Errorf("listing there: %+v", lst)
	}
	l.want(422, "socket", "GET", "/v1/internal/files?machine=pc&path="+filepath.Join(box, "none"), nil, nil)
}

// To a machine that writes in pieces (wire.CapWritePart): a file of 20 MB arrives whole, its
// sha256 the same; not over a file there, nor one made there meanwhile; a copy cut off leaves
// nothing at the place, nor its part beside it.
func TestCopyAcrossInPieces(t *testing.T) {
	t.Parallel()
	var hook atomic.Pointer[func(int64)]
	l, there, copyLast, copyCtx := acrossRig(t, false, func(s *Server) {
		s.copyPiece = func(done int64) {
			if f := hook.Load(); f != nil {
				(*f)(done)
			}
		}
	})
	box := filepath.Join(there, "box")
	os.MkdirAll(box, 0o700)
	big := filepath.Join(l.work, "big.bin")
	data := make([]byte, 20<<20+12345)
	for i := range data {
		data[i] = byte(i*7 + i>>13)
	}
	os.WriteFile(big, data, 0o600)
	sum := sha256.Sum256(data)
	parts := func() []string {
		m, _ := filepath.Glob(filepath.Join(box, ".*.part"))
		return m
	}

	code, res := copyLast(api.Copy{From: big, To: box, ToMachine: "pc"})
	if code != 200 || res.Error != "" || res.Path != filepath.Join(box, "big.bin") || res.Size != int64(len(data)) || res.Sha256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("20 MB to pc: %d %+v", code, res)
	}
	if got, _ := os.ReadFile(filepath.Join(box, "big.bin")); sha256.Sum256(got) != sum {
		t.Fatalf("there: %d bytes, not the same", len(got))
	}
	if p := parts(); len(p) != 0 {
		t.Errorf("parts left: %v", p)
	}
	// Not over a file there.
	if code, _ := copyLast(api.Copy{From: big, To: box, ToMachine: "pc"}); code != http.StatusConflict {
		t.Errorf("over a file there: %d", code)
	}
	// One made there while it is copied: kept as it is, the copy fails, its part gone.
	other := filepath.Join(box, "other.bin")
	f := func(done int64) {
		if done <= wire.MaxRead {
			os.WriteFile(other, []byte("mine"), 0o600)
		}
	}
	hook.Store(&f)
	if code, res := copyLast(api.Copy{From: big, To: other, ToMachine: "pc"}); code != 200 || res.Error == "" {
		t.Errorf("over one made meanwhile: %d %+v", code, res)
	}
	if b, _ := os.ReadFile(other); string(b) != "mine" {
		t.Errorf("the one made meanwhile: %d bytes", len(b))
	}
	// Cut off after its first piece: nothing at the place; its part dropped.
	ctx, cancel := context.WithCancel(context.Background())
	cut := filepath.Join(box, "cut.bin")
	g := func(done int64) {
		if done <= wire.MaxRead {
			cancel()
			time.Sleep(100 * time.Millisecond)
		}
	}
	hook.Store(&g)
	copyCtx(ctx, api.Copy{From: big, To: cut, ToMachine: "pc"})
	hook.Store(nil)
	for deadline := time.Now().Add(10 * time.Second); len(parts()) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("parts left: %v", parts())
		}
	}
	if _, err := os.Stat(cut); err == nil {
		t.Error("a file at the place of a copy cut off")
	}
}

// An attachment given to an agent at another computer (kumo, 2026-12-03, #623): copied first to
// its ~/Iridium/uploads/<channel>/, the line naming it there; again, the same copy; another file
// of the same name beside it; one too large keeps its path here, how to bring it under it.
func TestAttachmentsThere(t *testing.T) {
	t.Parallel()
	l, there, _, _ := acrossRig(t, false, nil)
	home := filepath.Join(there, "home")
	os.MkdirAll(home, 0o700)
	up := filepath.Join(l.work, ".iridium", "uploads")
	os.MkdirAll(up, 0o700)
	shot := filepath.Join(up, "图片 (1).png")
	os.WriteFile(shot, []byte("png bytes"), 0o600)
	ctx := context.Background()
	info, ok := l.s.gate().Find("pc")
	if !ok {
		t.Fatal("no pc")
	}
	pc := info.ID
	got := l.s.attachmentsAt(ctx, pc, "ch1", "look\n\n[附件] `"+shot+"`")
	want := filepath.Join(home, "Iridium", "uploads", "ch1", "图片 (1).png")
	if got != "look\n\n[附件] `"+want+"`" {
		t.Fatalf("given: %q", got)
	}
	if b, _ := os.ReadFile(want); string(b) != "png bytes" {
		t.Fatalf("there: %q", b)
	}
	if again := l.s.attachmentsAt(ctx, pc, "ch1", "[附件] `"+shot+"`"); again != "[附件] `"+want+"`" {
		t.Errorf("again: %q", again)
	}
	other := filepath.Join(l.work, "图片 (1).png")
	os.WriteFile(other, []byte("another picture"), 0o600)
	if got := l.s.attachmentsAt(ctx, pc, "ch1", "[附件] `"+other+"`"); got != "[附件] `"+filepath.Join(home, "Iridium", "uploads", "ch1", "图片 (1)-2.png")+"`" {
		t.Errorf("the same name: %q", got)
	}
	// Words that only look like one, a file not here: as they are.
	if got := l.s.attachmentsAt(ctx, pc, "ch1", "[附件] `/nowhere/x.png`"); got != "[附件] `/nowhere/x.png`" {
		t.Errorf("not here: %q", got)
	}
	big := filepath.Join(up, "big.bin")
	f, _ := os.Create(big)
	f.Truncate(farAttachMax + 1)
	f.Close()
	if got := l.s.attachmentsAt(ctx, pc, "ch1", "[附件] `"+big+"`"); !strings.HasPrefix(got, "[附件] `"+big+"`\n") || !strings.Contains(got, "ir cp host:"+big) {
		t.Errorf("too large: %q", got)
	}
}
