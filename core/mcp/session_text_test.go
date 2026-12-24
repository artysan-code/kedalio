package mcp

import (
	"strings"
	"testing"
)

// The plugin's hook tells the assistant that session_start is done: who may be speaking, what never to keep and what waits
// for the owner must be in it, and no word of the web.
func TestWhatComesBeforeAConversationMissesNothingAndNamesNoWebText(t *testing.T) {
	r, cloud, local, _ := webRig(t, true)
	rent := mustCall(t, local, "tasks_save", map[string]any{"title": "Pay the rent", "status": "doing"})
	mustCall(t, cloud, "tasks_save", map[string]any{"title": "zanzibar one", "priority": 1, "due": "2026-01-01"})
	mustCall(t, cloud, "tasks_save", map[string]any{"id": rent["id"], "title": "zanzibar two"})
	remember(t, cloud, "Venus is called zanzibar", "Venus")
	for _, dir := range []string{"", "/home/alice/work/venus"} {
		text, err := r.srv.SessionText(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Bob: chemistry", "Nothing about the falcon", "wait for their yes: 2"} {
			if !strings.Contains(text, want) {
				t.Errorf("%q: %q is not there:\n%s", dir, want, text)
			}
		}
		if strings.Contains(text, "zanzibar") {
			t.Errorf("%q: the web speaks in it:\n%s", dir, text)
		}
	}
}
