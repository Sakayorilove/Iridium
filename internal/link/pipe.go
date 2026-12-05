package link

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/coder/websocket"
)

// PipeMain is `iridium link-agent <session>`: the process of a session whose agent another
// Iridium runs (agent/far). It carries lines between the session (stdin, stdout) and this
// computer's daemon (its socket, IRIDIUM_SOCKET), which has the connection to that Iridium. The
// daemon gone, it dials again: its holder outlives a daemon. Stdin closed, it ends.
func PipeMain(args []string) int {
	sock := os.Getenv("IRIDIUM_SOCKET")
	if len(args) != 1 || sock == "" {
		fmt.Fprintln(os.Stderr, "usage: iridium link-agent <session> (IRIDIUM_SOCKET set)")
		return 2
	}
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := make(chan []byte)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			in <- append([]byte(nil), sc.Bytes()...)
		}
		cancel()
	}()
	out := bufio.NewWriter(os.Stdout)
	for ctx.Err() == nil {
		ws, _, err := websocket.Dial(ctx, "ws://ir/v1/internal/link/pipe/"+args[0], &websocket.DialOptions{HTTPClient: hc})
		if err != nil {
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
			}
			continue
		}
		ws.SetReadLimit(64 << 20)
		wctx, wcancel := context.WithCancel(ctx)
		go func() {
			defer wcancel()
			for {
				select {
				case <-wctx.Done():
					return
				case b := <-in:
					if ws.Write(wctx, websocket.MessageText, b) != nil {
						return
					}
				}
			}
		}()
		for {
			_, b, err := ws.Read(wctx)
			if err != nil {
				break
			}
			out.Write(b)
			out.WriteByte('\n')
			out.Flush()
		}
		wcancel()
		ws.CloseNow()
	}
	return 0
}
