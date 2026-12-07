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

// A project named with a mixed title had its card at the path the old slug made: it is still the card, and saving with
// base 0 does not make a second one.
func TestAMixedProjectNameStillFindsItsOldCard(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "alpha", "body": "# Alpha\n\nOld card.\n", "base_rev": 0})
	c := mustCall(t, s, "memory_read", map[string]any{"card": "Проект Alpha"})
	if c["path"] != "projects/alpha/card.md" || !strings.Contains(fmt.Sprint(c["body"]), "Old card") {
		t.Fatalf("read card = %v", c)
	}
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "card": "Проект Alpha", "body": "# Alpha\n\nNew.\n", "base_rev": 0}); !failed {
		t.Errorf("base 0 over the old card was accepted = %v", out)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "Проект Alpha", "body": "# Alpha\n\nNew.\n", "base_rev": c["rev"]})
}

// A mixed title gave `project.md` before non-Latin titles were kept: the page at that path is still the one the title means,
// and no duplicate is made beside it.
func TestAMixedTitleStillMeansThePageTheOldSlugMade(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "project.md", "base_rev": 0, "body": "# Project\n\nThe old page.\n"})
	rem := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Moved to Turin", "about": "Заметка Project"})
	if rem["remembered"] != "project.md" {
		t.Fatalf("remember(about) = %v, want the page at the old path", rem)
	}
	if r := mustCall(t, s, "memory_read", map[string]any{"path": "Заметка Project"}); !strings.Contains(r["body"].(string), "Turin") {
		t.Errorf("read by title = %v", r)
	}
	r := mustCall(t, s, "memory_read", map[string]any{"path": "project.md"})
	w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "Заметка Project", "base_rev": r["rev"], "body": "# Project\n\nRewritten.\n"})
	if w["written"] != "project.md" {
		t.Errorf("write by title = %v, want project.md", w)
	}
	mv := mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": "Заметка Project", "to": "Заметка Other"})
	if !strings.Contains(fmt.Sprint(mv), "заметка-other.md") {
		t.Errorf("move by title = %v", mv)
	}
	// with no page at the old path the title gets its own slug
	if w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "Заметка Fresh", "base_rev": 0, "body": "# Fresh\n\nA page with its own slug.\n"}); w["written"] != "заметка-fresh.md" {
		t.Errorf("a new mixed title = %v", w)
	}
}
