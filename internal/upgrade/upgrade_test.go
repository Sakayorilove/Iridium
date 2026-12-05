package upgrade

import (
	"errors"
	"testing"
)

type kv map[string]string

func (m kv) Kept(k string) string   { return m[k] }
func (m kv) Keep(k, v string) error { m[k] = v; return nil }
func nolog(string, ...any)          {}

// Each step runs once, in order; one that failed runs again next time.
func TestRun(t *testing.T) {
	m := kv{}
	var ran []string
	fail := true
	steps := []Step{
		{"a", func() error { ran = append(ran, "a"); return nil }},
		{"b", func() error {
			ran = append(ran, "b")
			if fail {
				return errors.New("not yet")
			}
			return nil
		}},
	}
	Run(m, steps, nolog)
	if len(ran) != 2 || m[Prefix+"a"] == "" || m[Prefix+"b"] != "" {
		t.Fatalf("first: %v %v", ran, m)
	}
	fail = false
	Run(m, steps, nolog)
	if len(ran) != 3 || ran[2] != "b" || m[Prefix+"b"] == "" {
		t.Fatalf("again: %v %v", ran, m)
	}
	Run(m, steps, nolog)
	if len(ran) != 3 {
		t.Fatalf("done ones ran: %v", ran)
	}
}
