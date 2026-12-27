package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// The saved views are gone, clients that knew them are not: the list they get is said to be unfiltered.
func TestTasksListSaysAViewIsNotAnArgument(t *testing.T) {
	s := newRig(t, nil).session(t)
	for name, v := range map[string]any{"view": "today", "views": true} {
		out := mustCall(t, s, "tasks_list", map[string]any{name: v})
		if got := fmt.Sprint(out["ignored"]); !strings.Contains(got, name) || !strings.Contains(got, "not an argument of tasks_list") {
			t.Errorf("%s: not said to be ignored: %v", name, out)
		}
	}
}

// A database written by an earlier version still holds the view pages: they are pages like any other.
func TestAnOldViewPageIsAnOrdinaryPage(t *testing.T) {
	r := newRig(t, nil)
	old := "---\nkind: concept\nstatus: todo, doing\nto: today\nsort: due\nlayout: list\n---\n\n# Today\n\nThe open tasks due today or earlier, oldest first.\n"
	if _, err := r.srv.cfg.Memory.Write(t.Context(), "views/today.md", old, "kedalio"); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	if out := mustCall(t, s, "memory_read", map[string]any{"path": "views/today.md"}); !strings.Contains(fmt.Sprint(out), "The open tasks due today") {
		t.Errorf("read: %v", out)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "views/today.md", "find": "oldest first", "replace": "newest last"})
	if reasons, _ := r.srv.ImportJudge(t.Context(), "views/mine.md", old); len(reasons) > 0 {
		t.Errorf("an old export's view does not import: %v", reasons)
	}
}
