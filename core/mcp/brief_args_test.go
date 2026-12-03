package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTasksBriefProjectAndDay(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Pay rent", "project": "work/a"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Water plants", "project": "work/b"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "File taxes", "project": "work/a", "due": "2031-03-04"})
	text := func(args map[string]any) string {
		b, _ := json.Marshal(mustCall(t, s, "tasks_brief", args))
		return string(b)
	}

	if all := text(map[string]any{}); !strings.Contains(all, "Pay rent") || !strings.Contains(all, "Water plants") {
		t.Errorf("a bare call lost tasks: %s", all)
	}
	only := text(map[string]any{"project": "work/a"})
	if !strings.Contains(only, "Pay rent") || strings.Contains(only, "Water plants") {
		t.Errorf("project filter: %s", only)
	}
	// seen from that day the task is today's, not a later one
	day := mustCall(t, s, "tasks_brief", map[string]any{"day": "2031-03-04"})
	if day["today"] != "2031-03-04" {
		t.Errorf("today = %v", day["today"])
	}
	if lt, _ := json.Marshal(day["later_today"]); !strings.Contains(string(lt), "File taxes") {
		t.Errorf("later_today = %s", lt)
	}
	for _, args := range []map[string]any{{"day": "tomorrow"}, {"project": "Bad Path"}} {
		if _, failed := call(t, s, "tasks_brief", args); !failed {
			t.Errorf("%v accepted", args)
		}
	}
}
