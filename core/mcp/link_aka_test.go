package mcp

import (
	"strings"
	"testing"
)

func TestMemoryReadShowsABacklinkWrittenWithAnAka(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/alice-smith.md",
		"body": "---\naka: [Ali]\n---\n# Alice Smith\n\nWorks at Acme.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/lunch.md",
		"body": "# Lunch\n\nWith [[ali]] on Friday.\n"})
	r := mustCall(t, s, "memory_read", map[string]any{"path": "people/alice-smith.md", "links": true})
	back, _ := r["links"].(map[string]any)["back"].([]any)
	if len(back) != 1 || back[0] != "notes/lunch.md" {
		t.Fatalf("back %v", r["links"])
	}
	h := mustCall(t, s, "memory_list", map[string]any{"what": "health"})
	if b := h["broken_links"].([]any); len(b) != 0 {
		t.Errorf("an aka link is not broken: %v", b)
	}
}

func TestMoveKeepsTheLinksWrittenWithAnAka(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/alice-smith.md",
		"body": "---\naka: [Ali]\n---\n# Alice Smith\n\nWorks at Acme.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/lunch.md",
		"body": "# Lunch\n\nWith [[Ali]] and [[alice-smith]].\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/only-aka.md",
		"body": "# Only aka\n\nWith [[Ali]].\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/by-path.md",
		"body": "# By path\n\nSee [[people/alice-smith]] and [[Alice-Smith.MD]].\n"})
	mv := mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": "people/alice-smith.md", "to": "people/alice-jones.md"})
	r := mustCall(t, s, "memory_read", map[string]any{"path": "notes/lunch.md"})
	body, _ := r["body"].(string)
	if !strings.Contains(body, "[[Ali]]") || !strings.Contains(body, "[[people/alice-jones]]") {
		t.Errorf("body %q", body)
	}
	r = mustCall(t, s, "memory_read", map[string]any{"path": "notes/by-path.md"})
	if body, _ := r["body"].(string); strings.Contains(body, "alice-smith") || strings.Contains(strings.ToLower(body), ".md]]") {
		t.Errorf("path links of a page with an aka are rewritten: %q", body)
	}
	for _, u := range mv["links_updated"].([]any) {
		if u == "notes/only-aka.md" {
			t.Errorf("a page that links only by aka does not change: %v", mv["links_updated"])
		}
	}
}
