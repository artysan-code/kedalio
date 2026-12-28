package mcp

import (
	"strings"
	"testing"
)

// The pages 1.15.0 made for what a web chat said (web/….web.md) are ordinary pages now: any client at full reads, finds,
// changes and removes them. No fact is put on one by itself.

const oldWebPage = "---\nkind: source\nis: web\norigin: a web chat\n---\n# Tea (from the web)\n\nSaid in web chats, one line at a time.\n\n## Notes\n\n- Alice drinks zanzibar tea (from the web, 2026-12-01)\n"

func TestAnOldWebPageIsReadEditedAndRemovedByAnyFullClient(t *testing.T) {
	r, web, local, up := cloudRig(t)
	const path = "web/notes/tea.web.md"
	asOld := func() {
		if _, err := r.store.Write(ctx, path, oldWebPage, "oauth:Claude [cloud]"); err != nil {
			t.Fatal(err)
		}
	}
	asOld()
	for _, q := range []map[string]any{{"query": "zanzibar tea"}, {"query": "zanzibar", "mode": "search"}} {
		got := toJSON(mustCall(t, local, "memory_recall", q))
		if !strings.Contains(got, path) || strings.Contains(got, "web chat: facts to use") {
			t.Errorf("%v: %s", q, got)
		}
	}
	// the upkeep runs with nobody watching: it still neither reads nor changes one by itself
	for tool, args := range map[string]map[string]any{
		"memory_read":  {"path": path},
		"memory_write": {"op": "edit", "path": path, "find": "zanzibar", "replace": "green"},
	} {
		if out, failed := call(t, up, tool, args); !denied(out, failed) {
			t.Errorf("upkeep %s: %v", tool, out)
		}
	}
	for name, s := range map[string]bool{"web": true, "computer": false} {
		c := local
		if s {
			c = web
		}
		asOld()
		mustCall(t, c, "memory_write", map[string]any{"op": "edit", "path": path, "find": "zanzibar", "replace": "green"})
		if got := toJSON(mustCall(t, c, "memory_read", map[string]any{"path": path})); !strings.Contains(got, "green tea") {
			t.Errorf("%s: %s", name, got)
		}
		mustCall(t, c, "memory_delete", map[string]any{"what": "page", "path": path})
		if d, _ := r.store.Get(ctx, path); d != nil {
			t.Errorf("%s: not removed", name)
		}
	}
}

func TestAFactNeverGoesToAnOldWebPage(t *testing.T) {
	r, web, local, _ := cloudRig(t)
	const path = "web/notes/tea.web.md"
	if _, err := r.store.Write(ctx, path, oldWebPage, "oauth:Claude [cloud]"); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		{"op": "remember", "text": "Alice drinks zanzibar tea at five", "about": "Tea (from the web)"},
		{"op": "remember", "text": "Alice drinks zanzibar tea at six", "about": "notes/tea"},
		{"op": "remember", "text": "Alice drinks zanzibar tea at seven"},
		{"op": "remember", "text": "Alice drinks zanzibar tea at eight", "about": "tea.web"},
	} {
		call(t, web, "memory_write", args)
		call(t, local, "memory_write", args)
	}
	if d, _ := r.store.Get(ctx, path); d == nil || d.Rev != 1 {
		t.Errorf("a fact was put on the old page: %+v", d)
	}
}
