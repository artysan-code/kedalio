package mcp

import "testing"

// A page known by another name is that page: remember puts a fact that names the alias there, and a new page under the
// alias is refused as a duplicate.
func TestAkaIsAnotherNameForRememberAndTheSimilarTitleCheck(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/lead-qualificator.md", "base_rev": 0,
		"body": "---\naka: [Qualificatore di contatti]\n---\n# Lead Qualificator\n\nScores incoming leads.\n"})

	rem := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Il Qualificatore di contatti ora usa le regole v2"})
	if rem["how"] != "named" || rem["remembered"] != "projects/lead-qualificator.md" {
		t.Errorf("remember by the alias = %v", rem)
	}

	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/qualificatore-di-contatti.md", "base_rev": 0,
		"body": "# Qualificatore di contatti\n\nSomething else.\n"})
	if !failed && out["refused"] != true {
		t.Errorf("a page under the alias was accepted: %v", out)
	}
}

// Two pages may share a nickname: a new page's aka is compared with the titles of the others, not with their aka.
func TestSharedAkaDoesNotMakeADuplicate(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/lead-qualificator.md", "base_rev": 0,
		"body": "---\naka: [Qualifier Engine]\n---\n# Lead Qualificator\n\nScores incoming leads.\n"})
	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/liquid-queue.md", "base_rev": 0,
		"body": "---\naka: [Qualifier Engine]\n---\n# Liquid Queue\n\nSomething else.\n"})
	if failed || out["refused"] == true {
		t.Errorf("a shared nickname blocked the page: %v", out)
	}
}
