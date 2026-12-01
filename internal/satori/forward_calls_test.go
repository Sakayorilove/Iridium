package satori

import (
	"strings"
	"testing"
)

func TestForwardCalls(t *testing.T) {
	in := `看 @Ann <message forward><message><author name="x"/>@Bob 你好 <at name="Cy"/></message></message> 完`
	out := ForwardCalls(in)
	if !strings.Contains(out, "@Ann") || strings.Contains(out, "@Bob") || !strings.Contains(out, `<at name="Cy"/>`) || strings.Contains(out, "forward") {
		t.Fatalf("got %q", out)
	}
	if got := ForwardCalls("plain @Bob"); got != "plain @Bob" {
		t.Fatalf("got %q", got)
	}
}
