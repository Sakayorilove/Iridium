package dsh

import (
	"reflect"
	"strings"
	"testing"

	"github.com/kumoSleeping/iridium/internal/agent"
)

// The probe's line, as dsh 0.2.2-rc.1 printed it with a DeepSeek key, among dsh's own output: each
// model under its provider's name; a provider without models offers none; efforts as ids (an
// older probe's) or with their names.
func TestParseProbe(t *testing.T) {
	out := "[llm-deepseek-api-key] model listing loaded 2 model(s)\n" +
		`IRIDIUM-CATALOG {"providers":[{"id":"deepseek-official","name":"DeepSeek","models":[{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash","efforts":["off","low","high","max"],"defaultEffort":"high","contextWindow":1048576},{"id":"deepseek-v4-pro","name":"DeepSeek-V4-Pro","description":"Stronger.","efforts":["off","low","high","max"]}]},{"id":"deepseek-account","name":"DeepSeek Account","models":[]}],"default":{"provider":"deepseek-official","model":"deepseek-flash"}}` + "\n"
	c, err := ParseProbe([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	want := agent.Catalog{Default: "deepseek-official/deepseek-flash", Models: []agent.Model{
		{Value: "deepseek-official/deepseek-flash", Name: "DeepSeek-V4.1-Flash", Group: "DeepSeek", Efforts: []string{"off", "low", "high", "max"}, Default: true, Context: 1048576},
		{Value: "deepseek-official/deepseek-v4-pro", Name: "DeepSeek-V4-Pro", Group: "DeepSeek", Description: "Stronger.", Efforts: []string{"off", "low", "high", "max"}},
	}}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("%+v", c)
	}
	// Two providers: each model under its own; one without efforts takes none; a provider's own
	// effort (Ultra) keeps its name.
	two := `IRIDIUM-CATALOG {"providers":[{"id":"a","name":"A","models":[{"id":"m","name":"M"}]},{"id":"b","name":"B","models":[{"id":"x/y","name":"Y","description":"d","efforts":[{"id":"high","name":"high"},{"id":"ultra","name":"Ultra"}]}]}],"default":null}`
	c, err = ParseProbe([]byte(two))
	if err != nil || len(c.Models) != 2 || c.Models[0].Group != "A" || !c.Models[0].NoEffort || c.Models[1].Value != "b/x/y" || c.Models[1].Group != "B" || c.Models[1].Description != "d" || c.Default != "" ||
		!reflect.DeepEqual(c.Models[1].Efforts, []string{"high", "ultra"}) || !reflect.DeepEqual(c.Models[1].EffortNames, map[string]string{"ultra": "Ultra"}) {
		t.Errorf("two: %+v %v", c, err)
	}
	if _, err := ParseProbe([]byte("dsh: warning\n")); err == nil {
		t.Error("no line")
	}
}

// A model value's route: its provider, and the model's id, which may have a '/' of its own; a
// value of no provider is none.
func TestRoute(t *testing.T) {
	for _, k := range []struct{ value, p, id string }{
		{"a/m", "a", "m"},
		{"b/x/y", "b", "x/y"},
		{"deepseek-flash", "", ""},
		{"/m", "", ""},
		{"a/", "", ""},
	} {
		if p, id, ok := Route(k.value); ok != (k.p != "") || ok && (p != k.p || id != k.id) {
			t.Errorf("%s: %s %s %v", k.value, p, id, ok)
		}
	}
}

func TestFileURL(t *testing.T) {
	if u := FileURL(`C:\Users\o\x y\probe.mjs`); u != "file:///C:/Users/o/x%20y/probe.mjs" {
		t.Error(u)
	}
	if u := FileURL("/tmp/a/probe.mjs"); u != "file:///tmp/a/probe.mjs" {
		t.Error(u)
	}
	if p := string(ProbePatch("file:///tmp/a'b.mjs")); !strings.Contains(p, "name: 'file:///tmp/a''b.mjs'") {
		t.Error(p)
	}
}
