package mcp

import (
	"fmt"
	"strings"
	"testing"
)

func TestPagesInANonLatinScriptKeepTheirTitlesAndOldPathsStillRead(t *testing.T) {
	s := newRig(t, nil).session(t)
	// a page the old function made for a title it half dropped
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "2026.md", "base_rev": 0, "body": "# Old\n\nMade by the old slug.\n"})
	w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "Заметки о проекте", "base_rev": 0, "body": "# Заметки\n\nПервая.\n"})
	if w["written"] != "заметки-о-проекте.md" {
		t.Fatalf("write = %v", w)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "Другая заметка", "base_rev": 0,
		"body": "# Другая\n\nСм. [[заметки-о-проекте]].\n"})
	if r := mustCall(t, s, "memory_read", map[string]any{"path": "заметки-о-проекте"}); !strings.Contains(r["body"].(string), "Первая") {
		t.Errorf("read by its path = %v", r)
	}
	if l := mustCall(t, s, "memory_read", map[string]any{"path": "другая-заметка.md"}); !strings.Contains(fmt.Sprint(l["links"]), "заметки-о-проекте.md") {
		t.Errorf("the wikilink does not resolve = %v", l)
	}
	if r := mustCall(t, s, "memory_read", map[string]any{"path": "2026.md"}); !strings.Contains(r["body"].(string), "old slug") {
		t.Errorf("the page of the old path = %v", r)
	}
	rem := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Нина переехала в Турин", "about": "Нина"})
	if rem["how"] != "new" || rem["remembered"] != "нина.md" {
		t.Errorf("remember new = %v", rem)
	}
}
