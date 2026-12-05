package revive

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Only a session whose holder ran here for that Iridium may it carry on.
func TestRanFor(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("join's state is XDG_STATE_HOME's on Linux")
	}
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	os.MkdirAll(filepath.Join(base, "iridium-join", "ir.otae.cc", "holds", "iridium-hold-a80a8ce3-60d2-4606-beb2-5efd4ab4ac86-mx976dso"), 0o700)
	for _, c := range []struct {
		address, id string
		want        bool
	}{
		{"https://ir.otae.cc", "a80a8ce3-60d2-4606-beb2-5efd4ab4ac86", true},
		{"https://ir.otae.cc/", "a80a8ce3-60d2-4606-beb2-5efd4ab4ac86", true},
		{"https://ir.kumo.ltd", "a80a8ce3-60d2-4606-beb2-5efd4ab4ac86", false}, // ran for another
		{"https://ir.otae.cc", "a80a8ce3", false},                              // not its whole ID
		{"https://ir.otae.cc", "*", false},
		{"https://ir.otae.cc", "../x", false},
		{"https://ir.otae.cc", "", false},
	} {
		if got := RanFor(c.address, c.id); got != c.want {
			t.Errorf("RanFor(%q, %q) = %v", c.address, c.id, got)
		}
	}
}
