package mcp

import (
	"strings"
	"testing"
)

// the night's summary: the pages the upkeep changed in the last 24 hours, absent when it changed none.
func TestSessionStartSaysWhatTheUpkeepChanged(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	if got := mustCall(t, s, "session_start", map[string]any{}); got["upkeep_changed"] != nil {
		t.Fatalf("nothing changed, yet upkeep_changed = %v", got["upkeep_changed"])
	}
	// written as the upkeep's author straight on the store: session_start is on the ops rig, which has no upkeep token
	write := func(p, body string, base int) {
		t.Helper()
		if _, err := r.store.WriteAt(ctx, p, body, upkeepAuthor, base); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"notes/a.md", "notes/b.md", "notes/c.md", "notes/d.md", "notes/e.md", "notes/f.md", "notes/g.md"} {
		write(p, "# "+p+"\n\nAlice has a cat.\n", 0)
	}
	// a second revision of one page is still one page
	write("notes/a.md", "# A\n\nAlice has a dog.\n", 1)
	// the owner's own page is not the night's
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/owner.md", "base_rev": 0, "body": "# Owner\n\nBob.\n"})

	got := mustCall(t, s, "session_start", map[string]any{})["upkeep_changed"].(map[string]any)
	if got["pages"] != float64(7) {
		t.Fatalf("pages = %v, want 7", got)
	}
	paths := got["paths"].([]any)
	if len(paths) != 5 {
		t.Fatalf("paths = %v, want at most 5", paths)
	}
	for _, p := range paths {
		if p == "notes/owner.md" {
			t.Fatalf("the owner's page is listed: %v", paths)
		}
	}
}

// an entry the upkeep places carries where it came from: the worklist gives the mark, and inbox_placed refuses the
// upkeep until the mark stands on a kept page.
func TestUpkeepInboxPlacedNeedsTheOriginMark(t *testing.T) {
	r, _ := upkeepRig(t, false)
	own := r.session(t)
	up := r.upkeepSession(t)
	mustCall(t, own, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "Alice drinks green tea every morning"})
	item := mustCall(t, up, "memory_upkeep", map[string]any{"op": "worklist", "job": "inbox"})["items"].([]any)[0].(map[string]any)
	key, mark := item["key"].(string), item["mark"].(string)
	if !strings.HasPrefix(mark, "(from inbox, 20") {
		t.Fatalf("mark = %q", mark)
	}
	mustCall(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/tea.md", "base_rev": 0,
		"body": "# Tea\n\nAlice drinks green tea every morning.\n"})
	args := map[string]any{"op": "inbox_placed", "items": []string{key}, "kept_in": []string{"notes/tea.md"}}
	out, failed := call(t, up, "memory_upkeep", args)
	if !failed || !strings.Contains(problemOf(out), mark) {
		t.Fatalf("placed without the mark = %v, failed %v", out, failed)
	}
	if n, _ := r.srv.inboxCount(ctx); n != 1 {
		t.Fatalf("the inbox holds %d entries after a refusal", n)
	}
	mustCall(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/tea.md", "base_rev": 1,
		"body": "# Tea\n\nAlice drinks green tea every morning. " + mark + "\n"})
	if got := mustCall(t, up, "memory_upkeep", args); got["removed"] != float64(1) {
		t.Fatalf("placed with the mark = %v", got)
	}
}
