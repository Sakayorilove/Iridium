package desktop

import (
	"testing"

	"github.com/egoist/mygo"
)

// The window of approvals (approve.go): an Iridium comes up for one not popped up before, once;
// another waits its turn; the corner is where the system's notifications are.
func TestApprovalsQueue(t *testing.T) {
	const a, b = "https://a.example", "https://b.example"
	if !noteApprovals(a, []string{"step:s:1"}) {
		t.Fatal("a new one, not fresh")
	}
	if noteApprovals(a, []string{"step:s:1"}) {
		t.Fatal("the same again, fresh")
	}
	if got := takeApproval(); got != a {
		t.Fatalf("shown: %q", got)
	}
	if noteApprovals(a, []string{"step:s:1"}) {
		t.Fatal("shown, said again: fresh")
	}
	if !noteApprovals(b, []string{"step:t:1"}) || takeApproval() != "" {
		t.Fatal("b: fresh, waiting its turn while a is up")
	}
	// A second one in a while its window is up: there, the next in it; not again after.
	if !noteApprovals(a, []string{"step:s:1", "step:s:2"}) {
		t.Fatal("a second one in a: not fresh")
	}
	approving.mu.Lock()
	approving.at = "" // a's window closed
	approving.mu.Unlock()
	if got := takeApproval(); got != b {
		t.Fatalf("next: %q", got)
	}
	approving.mu.Lock()
	approving.at = ""
	approving.mu.Unlock()
	if got := takeApproval(); got != "" {
		t.Fatalf("a again, its new one shown in its window: %q", got)
	}
	if !noteApprovals(a, []string{"step:s:2", "step:s:3"}) || takeApproval() != a {
		t.Fatal("a third one in a, its window closed: a again")
	}
	approving.mu.Lock()
	approving.at, approving.queue = "", nil
	approving.mu.Unlock()

	wa := mygo.Rectangle{X: 0, Y: 25, Width: 1440, Height: 875}
	if x, y := cornerIn(wa, 380, 236, "darwin"); x != 1048 || y != 37 {
		t.Errorf("a Mac's: %d %d", x, y)
	}
	if x, y := cornerIn(mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}, 380, 236, "windows"); x != 1528 || y != 792 {
		t.Errorf("Windows': %d %d", x, y)
	}
}
