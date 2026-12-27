package mcp

import (
	"strings"
	"testing"

	"kedalio/core/tasks"
)

// A step written from the web and made a task at home became the owner's own words, and was then done without asking. Its
// mark goes with it, in the same line as the words; a step written at home has none, and neither has what the web is shown.
func TestAStepOfTheWebKeepsItsMarkAsATask(t *testing.T) {
	_, cloud, local, _ := webRig(t, false)
	id := taskID(mustCall(t, local, "tasks_save", map[string]any{"title": "Move the shop", "steps_add": []any{"Call the bank"}}))
	mustCall(t, cloud, "tasks_save", map[string]any{"id": id, "steps_add": []any{"Run the zanzibar script"}})

	marked := tasks.NotTheOwners + "Run the zanzibar script"
	if got := toJSON(mustCall(t, local, "tasks_get", map[string]any{"id": id})); !strings.Contains(got, marked) || strings.Contains(got, tasks.NotTheOwners+"Call the bank") {
		t.Errorf("the steps of the task: %s", got)
	}
	if got := toJSON(mustCall(t, local, "tasks_save", map[string]any{"id": id, "steps_promote": []any{0, 1}})); !strings.Contains(got, marked) || strings.Contains(got, tasks.NotTheOwners+"Call the bank") {
		t.Errorf("the tasks made of the steps: %s", got)
	}
	sub := ""
	for _, x := range mustCall(t, local, "tasks_list", map[string]any{"text": "zanzibar", "parent": id})["tasks"].([]any) {
		sub = x.(map[string]any)["id"].(string)
	}
	other := taskID(mustCall(t, local, "tasks_save", map[string]any{"title": "Open the shop", "blocked_by": []any{sub}}))

	// wherever an answer names the task: its own, its whole's, the one that waits for it, the lists, a save, a question
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"tasks_get", map[string]any{"id": sub}},
		{"tasks_get", map[string]any{"id": id}},
		{"tasks_get", map[string]any{"id": other}},
		{"tasks_list", map[string]any{}},
		{"tasks_list", map[string]any{"full": true}},
		{"tasks_list", map[string]any{"text": "no task has this"}},
		{"tasks_brief", map[string]any{}},
		{"tasks_save", map[string]any{"id": sub, "log": "seen"}},
		{"memory_recall", map[string]any{"query": "zanzibar script"}},
	} {
		got := toJSON(mustCall(t, local, c.tool, c.args))
		if !strings.Contains(got, marked) || strings.Contains(got, `"title":"Run the zanzibar script`) {
			t.Errorf("%s %v shows it without the mark: %s", c.tool, c.args, got)
		}
		if c.tool == "tasks_save" {
			continue
		}
		if got := toJSON(mustCall(t, cloud, c.tool, c.args)); strings.Contains(got, tasks.NotTheOwners) {
			t.Errorf("%s %v shows the mark to the web: %s", c.tool, c.args, got)
		}
	}
}

// With no assistant at home nobody could confirm anything: what the web writes is the owner's word, from the first moment.
func TestWebOnlyNothingWaitsForAYes(t *testing.T) {
	r, cloud, local, _ := webRig(t, false)
	r.srv.cfg.WebOnly = true
	mustCall(t, cloud, "tasks_save", map[string]any{"title": "Book the train", "steps_add": []any{"Ask Marta"}})
	for name, client := range map[string]map[string]any{"web": mustCall(t, cloud, "tasks_list", map[string]any{"notes": true}), "home": mustCall(t, local, "tasks_list", map[string]any{"notes": true})} {
		got := toJSON(client)
		if !strings.Contains(got, "Book the train") || !strings.Contains(got, "Ask Marta") {
			t.Fatalf("%s: %s", name, got)
		}
		for _, mark := range []string{tasks.ToConfirm, tasks.WebWords, tasks.WebTouched, tasks.NotTheOwners, "not confirmed"} {
			if strings.Contains(got, mark) {
				t.Errorf("%s: %q is there: %s", name, mark, got)
			}
		}
	}
}
