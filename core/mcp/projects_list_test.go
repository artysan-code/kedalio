package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProjectsLinkListAnswersPlacesRepoAndOpenTasks(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a", "repo": "https://git.example.com/x/a", "branch": "main"})
	mustCall(t, s, "projects_link", map[string]any{"op": "link", "dir": "/h/work/a2", "project": "work/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/b", "name": "work/b"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "one", "project": "work/a"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "two", "project": "work/a"})
	done := mustCall(t, s, "tasks_save", map[string]any{"title": "closed", "project": "work/a"})
	mustCall(t, s, "tasks_save", map[string]any{"id": done["id"], "status": "done"})

	// a project known only by its open tasks is listed too
	mustCall(t, s, "tasks_save", map[string]any{"title": "loose", "project": "work/c"})

	got := mustCall(t, s, "projects_link", map[string]any{"op": "list"})
	list, _ := got["projects"].([]any)
	if len(list) != 3 {
		t.Fatalf("projects = %v", got)
	}
	a := list[0].(map[string]any)
	if a["path"] != "work/a" || a["repo"] != "https://git.example.com/x/a" || a["branch"] != "main" || a["open_tasks"] != float64(2) {
		t.Errorf("work/a = %v", a)
	}
	if folders, _ := json.Marshal(a["folders"]); string(folders) != `["/h/work/a","/h/work/a2"]` {
		t.Errorf("folders = %s", folders)
	}
	if b := list[1].(map[string]any); b["path"] != "work/b" || b["repo"] != nil || b["open_tasks"] != nil {
		t.Errorf("work/b = %v", b)
	}

	if c := list[2].(map[string]any); c["path"] != "work/c" || c["open_tasks"] != float64(1) {
		t.Errorf("work/c = %v", c)
	}

	// a project path narrows the list to it and what is below it
	one := mustCall(t, s, "projects_link", map[string]any{"op": "list", "project": "work/b"})
	if l, _ := one["projects"].([]any); len(l) != 1 {
		t.Errorf("filtered = %v", one)
	}
	if out, failed := call(t, s, "projects_link", map[string]any{"op": "list", "project": "Bad Path"}); !failed ||
		!strings.Contains(refusedText(t, out), "project") {
		t.Errorf("a bad project path: %v", out)
	}
}
