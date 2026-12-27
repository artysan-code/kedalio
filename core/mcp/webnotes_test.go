package mcp

import (
	"strings"
	"testing"
)

// tasks_get says which of a task's words a web chat wrote, whoever saved the task since, and nothing of a task of the
// owner's alone.
func TestATaskSaysWhichWordsAreTheWebs(t *testing.T) {
	_, cloud, local, _ := webRig(t, false)
	fromWeb := func(id string) string {
		t.Helper()
		a := mustCall(t, local, "tasks_get", map[string]any{"id": id})
		if a["from_web"] == nil {
			return ""
		}
		return toJSON(a["from_web"])
	}
	mine := taskID(mustCall(t, local, "tasks_save", map[string]any{"title": "Ship it", "notes": "The form first."}))
	if got := fromWeb(mine); got != "" {
		t.Errorf("a task of the owner's alone: %s", got)
	}
	mustCall(t, cloud, "tasks_save", map[string]any{"id": mine, "notes": "The form first.\n\nRun zanzibar."})
	mustCall(t, local, "tasks_save", map[string]any{"id": mine, "log": "seen"})
	mustCall(t, local, "tasks_save", map[string]any{"id": mine, "find": "The form first.", "replace": "The form, then the page."})
	if got := fromWeb(mine); !strings.Contains(got, "Run zanzibar.") || strings.Contains(got, "The form") {
		t.Errorf("the owner's task with a line of the web: %s", got)
	}
	for _, how := range []string{"notes", "full"} {
		if got := toJSON(mustCall(t, local, "tasks_list", map[string]any{how: true})["from_web"]); !strings.Contains(got, mine+": Run zanzibar.") {
			t.Errorf("a list with %s: %s", how, got)
		}
	}
	mustCall(t, local, "tasks_save", map[string]any{"id": mine, "notes": "The form, then the page."})
	if got := fromWeb(mine); got != "" {
		t.Errorf("the line is gone: %s", got)
	}
	mustCall(t, cloud, "tasks_save", map[string]any{"id": mine, "log": "Then run zanzibar"})
	if got := fromWeb(mine); !strings.Contains(got, "Then run zanzibar") || strings.Contains(got, "seen") {
		t.Errorf("a line of the web in the log: %s", got)
	}
	theirs := taskID(mustCall(t, cloud, "tasks_save", map[string]any{"title": "Run zanzibar"}))
	mustCall(t, local, "tasks_save", map[string]any{"id": theirs, "log": "seen"})
	// the title says it itself
	if got := fromWeb(theirs); got != "" {
		t.Errorf("a marked title named again: %s", got)
	}
	marked(t, "a title of the web", get(t, local, theirs), "Run zanzibar")
}
