package mcp

import "testing"

func TestTasksSaveMovesATaskByIdAndNullClearsTheProject(t *testing.T) {
	s := newOpsRig(t).session(t)
	t1 := mustCall(t, s, "tasks_save", map[string]any{"title": "Pay the invoice", "project": "work/a"})
	got := mustCall(t, s, "tasks_save", map[string]any{"id": t1["id"], "project": "work/b", "log": "moved"})
	if got["project"] != "work/b" {
		t.Fatalf("moved with a log: %v", got)
	}
	got = mustCall(t, s, "tasks_save", map[string]any{"id": t1["id"], "project": "work/c"})
	if got["project"] != "work/c" {
		t.Fatalf("moved alone: %v", got)
	}
	got = mustCall(t, s, "tasks_save", map[string]any{"id": t1["id"], "project": nil})
	if p, ok := got["project"]; ok && p != "" {
		t.Fatalf("project not cleared: %v", got)
	}
}
