package gui

import (
	"encoding/json"
	"testing"
)

func TestCommandOptions(t *testing.T) {
	raw := `{"id":"1","application_id":"2","version":"3","type":1,"name":"hablar","description":"d","options":[
		{"type":3,"name":"texto","required":true},{"type":3,"name":"voz","required":true,"choices":[{"name":"Ana","value":"ana"}]},{"type":4,"name":"vel"}]}`
	cmd := new(appCommand)
	if err := json.Unmarshal([]byte(raw), cmd); err != nil {
		t.Fatal(err)
	}
	e := flattenCommand(cmd, cmdApp{})[0]
	c := &chatView{}
	opts, err := c.commandOptions(e, "texto: hola que tal voz: ana vel: 2")
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 3 || opts[0]["value"] != "hola que tal" || opts[1]["value"] != "ana" || opts[2]["value"] != int64(2) {
		t.Fatalf("got %v", opts)
	}
	if _, err := c.commandOptions(e, "texto: hola"); err == nil {
		t.Fatal("a missing required option was taken")
	}

	sub := `{"id":"1","application_id":"2","version":"3","type":1,"name":"ia","options":[{"type":1,"name":"reset","options":[]},{"type":2,"name":"cfg","options":[{"type":1,"name":"set","options":[{"type":3,"name":"x","required":true}]}]}]}`
	cmd = new(appCommand)
	json.Unmarshal([]byte(sub), cmd)
	es := flattenCommand(cmd, cmdApp{})
	if len(es) != 2 || es[0].name() != "ia reset" || es[1].name() != "ia cfg set" {
		t.Fatalf("got %d entries", len(es))
	}
}
