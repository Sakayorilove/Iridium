package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ir sh and ir cp at the host: ir api's shell and files/copy, short; their usage when misused.
func TestShCp(t *testing.T) {
	_, work := rig(t)
	if r := ir("sh", "host:"+work, "--", "echo", "hi-$((40+2))", "&&", "pwd"); r.code != 0 || !strings.Contains(r.out, "hi-42") || !strings.Contains(r.out, work) {
		t.Fatalf("ir sh: %+v", r)
	}
	if r := ir("sh", "host", "exit 4"); r.code != 4 {
		t.Errorf("ir sh's exit code: %+v", r)
	}
	if r := ir("sh", "host"); r.code != 1 || !strings.Contains(r.err, "usage: ir sh") {
		t.Errorf("ir sh with no command: %+v", r)
	}
	src, dst := filepath.Join(work, "a.txt"), filepath.Join(work, "b.txt")
	if err := os.WriteFile(src, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := ir("cp", src, dst); r.code != 0 {
		t.Fatalf("ir cp: %+v", r)
	}
	if b, _ := os.ReadFile(dst); string(b) != "one" {
		t.Errorf("ir cp wrote %q", b)
	}
	if r := ir("cp", src); r.code != 1 || !strings.Contains(r.err, "usage: ir cp") {
		t.Errorf("ir cp with one path: %+v", r)
	}
}
