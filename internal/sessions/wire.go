package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/kumoSleeping/iridium/internal/access"
	"github.com/kumoSleeping/iridium/internal/api"
	"github.com/kumoSleeping/iridium/internal/files"
	"github.com/kumoSleeping/iridium/internal/pathsafe"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/transcript"
)

// The connection between two Iridiums for sessions (docs/link.md "会话接口"): the one that runs
// them (A) dials the one that has them in its channels (B) and serves its calls; B is told what
// happens in the sessions it watches. One Msg a message, each way.

// Path is where A dials B.
const Path = "/v1/internal/link/sessions"

// Msg is one message of the connection.
type Msg struct {
	// A call (B to A): ID, M the method of Sessions (or Open, Close), A its arguments in order,
	// its context left out. Its reply (A to B): the same ID, R what it gave but its error, or E.
	ID int64             `json:"id,omitempty"`
	M  string            `json:"m,omitempty"`
	A  []json.RawMessage `json:"a,omitempty"`
	R  []json.RawMessage `json:"r,omitempty"`
	E  *Err              `json:"e,omitempty"`
	// Hello (A to B, first): what A answers. B to A, after its first Sub: what B takes of A
	// beyond the calls (Takes; an Iridium before 0.2.111 says nothing).
	Hello *Hello `json:"hello,omitempty"`
	// Sub (B to A): the sessions B watches now, all of them (none: an empty list).
	Sub *[]string `json:"sub,omitempty"`
	// What happens in session S (A to B): a notice, a state of A's hub ({key, value}: the
	// session's, its context's), a piece of what its agent writes.
	S      string          `json:"s,omitempty"`
	Notice *session.Notice `json:"notice,omitempty"`
	State  json.RawMessage `json:"state,omitempty"`
	Draft  *api.DraftEvent `json:"draft,omitempty"`
}

// Hello is what A says first: the methods it answers, its version.
type Hello struct {
	Methods []string `json:"methods"`
	Version string   `json:"version,omitempty"`
	// Takes (B's): what B takes of A beyond the calls: TakesIr.
	Takes []string `json:"takes,omitempty"`
	// Gives (A's): what A sends B beyond the calls, where B takes it: TakesIr (an agent's ir in a
	// turn B called goes to B). One before 0.2.111 says none.
	Gives []string `json:"gives,omitempty"`
}

// TakesIr: B takes the ir of an agent A runs for it in a turn B called (route.Call.Ir), sent
// on by A with A's TOKEN for B and the session B's (docs/route.md "接缝").
const TakesIr = "ir"

// Err is a call's error, by kind, that B makes its own of again (the same status on its pages as
// for a session of its own).
type Err struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

const (
	codeNotFound = "not_found"
	codeNotLive  = "not_live"
	codeNoBlock  = "no_block"
	codeBad      = "bad_request"
	codeDenied   = "forbidden"
	codeTimeout  = "timeout"
	codeNoFile   = "no_file"
	codeOutside  = "outside"
	codeOther    = "error"
)

func errOf(err error) *Err {
	code := codeOther
	switch {
	case errors.Is(err, session.ErrNotFound):
		code = codeNotFound
	case errors.Is(err, transcript.ErrNoBlock):
		code = codeNoBlock
	case errors.Is(err, files.ErrNoRef), errors.Is(err, os.ErrNotExist):
		code = codeNoFile
	case errors.Is(err, pathsafe.ErrDenied), errors.Is(err, pathsafe.ErrOutside):
		code = codeOutside
	case errors.Is(err, session.ErrNotLive), errors.Is(err, session.ErrElsewhere), errors.Is(err, session.ErrOtherComputer), errors.Is(err, session.ErrSubagent):
		code = codeNotLive
	case errors.Is(err, context.DeadlineExceeded):
		code = codeTimeout
	case access.IsDenied(err):
		code = codeDenied
	case errors.Is(err, session.ErrBadRequest):
		code = codeBad
	}
	return &Err{Code: code, Text: err.Error()}
}

func (e *Err) err() error {
	switch e.Code {
	case codeNotFound:
		return fmt.Errorf("%w (%s)", session.ErrNotFound, e.Text)
	case codeNoBlock:
		return fmt.Errorf("%w (%s)", transcript.ErrNoBlock, e.Text)
	case codeNoFile:
		return fmt.Errorf("%w (%s)", files.ErrNoRef, e.Text)
	case codeOutside:
		return fmt.Errorf("%w (%s)", pathsafe.ErrDenied, e.Text)
	case codeNotLive:
		return fmt.Errorf("%w (%s)", session.ErrNotLive, e.Text)
	case codeTimeout:
		return fmt.Errorf("%w (%s)", context.DeadlineExceeded, e.Text)
	case codeDenied:
		return &access.Denied{Reason: e.Text}
	case codeBad:
		return fmt.Errorf("%w: %s", session.ErrBadRequest, e.Text)
	}
	return errors.New(e.Text)
}

var (
	// ErrOffline: the Iridium the session runs at is not connected.
	ErrOffline = fmt.Errorf("%w: the Iridium it runs at is not connected", session.ErrNotLive)
	// ErrOlder: it is, but answers no such call (an older version).
	ErrOlder = fmt.Errorf("%w: the Iridium it runs at is of an older version", session.ErrNotLive)
)

// Conn is the connection's end: messages read one at a time, written from any goroutine.
type Conn interface {
	Read(ctx context.Context) (Msg, error)
	Write(ctx context.Context, m Msg) error
}

// WS is Conn over a WebSocket, a message a text message.
type WS struct {
	C  *websocket.Conn
	mu sync.Mutex
}

func (w *WS) Read(ctx context.Context) (Msg, error) {
	var m Msg
	_, b, err := w.C.Read(ctx)
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

func (w *WS) Write(ctx context.Context, m Msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return w.C.Write(ctx, websocket.MessageText, b)
}
