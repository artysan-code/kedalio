package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// a section of notes is many facts: a passage cut from its beginning showed the first and hid the one that matched
func TestSearchShowsTheLineThatMatched(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	for i := range 8 {
		mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "me", "text": fmt.Sprintf("Fact number %d says something long enough to fill the passage by itself.", i)})
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "me", "text": "The meetup talk is titled Slow Software."})
	out := mustCall(t, s, "memory_recall", map[string]any{"mode": "search", "query": "meetup talk title"})
	if text := fmt.Sprint(out["results"]); !strings.Contains(text, "Slow Software") {
		t.Errorf("the matching line is not shown: %s", text)
	}
}
