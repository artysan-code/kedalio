package mcp

import (
	"strings"
	"testing"
)

// A secret in a page's path is as stored as one in its body: the path is listed, indexed and shown to every client.
func TestMemoryWriteRefusesASecretInThePath(t *testing.T) {
	r := newRig(t, swordfishMask)
	s := r.session(t)
	body := "# Tea\n\nHow the owner likes tea."
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/tea.md", "body": body})
	for name, args := range map[string]map[string]any{
		"token shape in write": {"op": "write", "path": "notes/" + ghpFake + ".md", "body": body, "distinct": true},
		"aws key in write":     {"op": "write", "path": "notes/" + awsFake + ".md", "body": body, "distinct": true},
		"value in write":       {"op": "write", "path": "notes/swordfish.md", "body": body, "distinct": true},
		"token shape in move":  {"op": "move", "from": "notes/tea.md", "to": "notes/" + ghpFake + ".md"},
	} {
		out, _ := call(t, s, "memory_write", args)
		if out["refused"] != true || !strings.Contains(problemOf(out), "path") || !strings.Contains(problemOf(out), "secret") {
			t.Errorf("%s: %v", name, out)
		}
		if strings.Contains(problemOf(out), "ghp_") || strings.Contains(problemOf(out), "AKIA") {
			t.Errorf("%s: the refusal quotes the secret: %v", name, out)
		}
	}
	if d, _ := r.store.Get(ctx, "notes/"+ghpFake+".md"); d != nil {
		t.Errorf("the page was written")
	}
	// the same call with an ordinary path goes through
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/green-tea.md", "body": body, "distinct": true})
	mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": "notes/green-tea.md", "to": "notes/black-tea.md"})
}
