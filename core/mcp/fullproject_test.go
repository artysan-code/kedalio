package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// one session saved under the project's long name, the next asked with the folder's: it was told «no tasks» and said so
func TestAShortProjectNameFindsItsTasks(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Add the RSS feed", "project": "work/fieldnotes"})
	for _, name := range []string{"fieldnotes", "work/fieldnotes", "Fieldnotes"} {
		if out := mustCall(t, s, "tasks_list", map[string]any{"project": name}); fmt.Sprint(out["count"]) != "1" {
			t.Errorf("tasks_list %s: %v", name, out)
		}
	}
	if out := mustCall(t, s, "session_start", map[string]any{"project": "fieldnotes"}); out["project"] != "work/fieldnotes" {
		t.Errorf("session_start: %v", out)
	}
	// two projects that end the same way: neither is guessed, and the answer names them
	mustCall(t, s, "tasks_save", map[string]any{"title": "Print it", "project": "personal/fieldnotes"})
	out := mustCall(t, s, "tasks_list", map[string]any{"project": "fieldnotes"})
	if note, _ := out["note"].(string); fmt.Sprint(out["count"]) != "0" || !strings.Contains(note, "work/fieldnotes") || !strings.Contains(note, "personal/fieldnotes") {
		t.Errorf("a name that fits two projects: %v", out)
	}
	// no project of that name: said, not «0» as if it had nothing to do
	out = mustCall(t, s, "tasks_list", map[string]any{"project": "gardening"})
	if note, _ := out["note"].(string); !strings.Contains(note, "no project is called «gardening»") || !strings.Contains(note, "projects_link") {
		t.Errorf("a project that is not there: %v", out)
	}
	// one that is there with nothing left to do is just that
	id := mustCall(t, s, "tasks_save", map[string]any{"title": "Close the books", "project": "work/accounts"})["id"]
	mustCall(t, s, "tasks_save", map[string]any{"id": id, "status": "done"})
	if out := mustCall(t, s, "tasks_list", map[string]any{"project": "accounts"}); out["note"] != nil || fmt.Sprint(out["count"]) != "0" {
		t.Errorf("a project with no open task: %v", out)
	}
}
