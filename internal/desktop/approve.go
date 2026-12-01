package desktop

import (
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// What waits on your yes or no (kumo, 2026-12-01; docs/app.md "审批"): an Iridium's page tells
// the app the approvals there (railstatus.ts, with the rail's lamps); one not popped up before
// comes up in a small window of its own in the corner where the system's notifications are: top
// right on a Mac (and Linux), bottom right on Windows. It shows that Iridium's own page of them
// (web/src/approve.tsx, #/approve): one at a time, the next as one is answered; none left, it
// closes. Approvals of several Iridiums wait their turn, one window at a time.
//
// Not the system's own notification: the one mygo shows has a title and words, no keys to
// approve or refuse with (and keys of one's own there need the system's notification frameworks
// called directly, with cgo on Windows' side). An ordinary window, made when one is wanted and
// closed after, as the request panel (ask.go): no frameless one on a Mac, no transparent one,
// none made ahead and hidden (docs/app.md "应用页面").

// approveName is the page's name (bridge.go named): not one of the windows' Iridiums' (shows).
const approveName = "approve"

// The window's size.
const approveW, approveH = 380, 236

var approving struct {
	mu    sync.Mutex
	seen  map[string]map[string]bool // by Iridium: the approvals popped up already
	queue []string                   // Iridiums with one not popped up yet, in turn
	win   *mygo.Window
	at    string // the Iridium the window shows
}

// approvalsSaid: server's page says what waits on you there (ids). A new one, and none on
// screen: its window comes up; one there already: that Iridium waits its turn.
func (u *ui) approvalsSaid(server string, ids []string) {
	if noteApprovals(server, ids) {
		go u.nextApproval()
	}
}

// noteApprovals keeps what server says waits there: whether one is new (not told before); one
// not popped up yet puts its Iridium in the queue, unless shown or there already.
func noteApprovals(server string, ids []string) (fresh bool) {
	approving.mu.Lock()
	defer approving.mu.Unlock()
	if approving.seen == nil {
		approving.seen = map[string]map[string]bool{}
	}
	// By id: popped up (true), or told and waiting its turn (false).
	seen := approving.seen[server]
	now := map[string]bool{}
	waits := false
	for _, id := range ids {
		v, had := seen[id]
		// Its Iridium's window up: the page there shows it, the next of them.
		v = v || approving.at == server
		now[id] = v
		fresh = fresh || !had
		waits = waits || !v
	}
	approving.seen[server] = now // those no longer waiting forgotten
	if waits && approving.at != server && !slices.Contains(approving.queue, server) {
		approving.queue = append(approving.queue, server)
	}
	return fresh
}

// takeApproval is the next Iridium in the queue, its approvals marked popped up, and it the one
// shown; "": none, or a window up already.
func takeApproval() string {
	approving.mu.Lock()
	defer approving.mu.Unlock()
	if approving.win != nil || approving.at != "" || len(approving.queue) == 0 {
		return ""
	}
	server := approving.queue[0]
	approving.queue = approving.queue[1:]
	for id := range approving.seen[server] {
		approving.seen[server][id] = true
	}
	approving.at = server
	return server
}

// nextApproval opens the window for the next Iridium waiting its turn, if none is up; from any
// goroutine, as the request panel's (ask.go).
func (u *ui) nextApproval() {
	server := takeApproval()
	if server == "" {
		return
	}

	localCookie(server, appLog())
	c, _ := loadConfig()
	x, y := approveCorner(approveW, approveH)
	win := mygo.NewWindow(bare(mygo.WindowOptions{
		Title: "Iridium", URL: themed(strings.TrimSuffix(server, "/") + "/#/approve"),
		Page:  pageOptions(originOf(server), css(pageCSS)+pageJS, c.Zoom),
		Width: approveW, Height: approveH, X: x, Y: y,
		DisableResize: true, AlwaysOnTop: true, DisableMaximize: true, DisableMinimize: true,
	}))
	guard(win.Page(), originOf(server))
	u.named(win.Page(), approveName)
	win.OnClose(func(*mygo.CloseEvent) {
		approving.mu.Lock()
		if approving.win == win {
			approving.win, approving.at = nil, ""
		}
		approving.mu.Unlock()
		go u.nextApproval()
	})
	approving.mu.Lock()
	approving.win = win
	approving.mu.Unlock()
	appLog()("approvals of %s: their window", server)
}

// approveCorner is where a w by h window goes: the corner of the main screen's work area where
// the system's notifications come, 12 points in from its edges.
func approveCorner(w, h int) (x, y int) {
	wa := mygo.Screen.PrimaryDisplay().WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		return 0, 0 // none known: mygo centres it
	}
	return cornerIn(wa, w, h, runtime.GOOS)
}

// cornerIn is approveCorner's place in work area wa on system goos: top right, bottom right on
// Windows.
func cornerIn(wa mygo.Rectangle, w, h int, goos string) (x, y int) {
	const gap = 12
	x = wa.X + wa.Width - w - gap
	y = wa.Y + gap
	if goos == "windows" {
		y = wa.Y + wa.Height - h - gap
	}
	return max(x, wa.X), max(y, wa.Y)
}
