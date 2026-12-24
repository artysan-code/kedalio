package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"kedalio/core/tasks"
)

func TestSimilarOpenFindsTheSameWorkInOtherWords(t *testing.T) {
	var all []tasks.Task
	add := func(title string) tasks.Task {
		x := tasks.Task{ID: fmt.Sprintf("t-20261224-%06d", len(all)), Title: title, Status: tasks.Todo}
		all = append(all, x)
		return x
	}
	for _, title := range []string{"Renew the passport", "Pay the F24 of November", "Site: write the price list", "Site: write the opening hours",
		"Site: take the photos of the cakes", "Call the plumber about the sink", "Phase 1: move the pages", "Phase 2: move the tasks"} {
		add(title)
	}
	for _, c := range []struct{ title, want string }{
		{"Renew my passport", "Renew the passport"},
		{"F24 November: pay", "Pay the F24 of November"},
		{"Price list of the site", "Site: write the price list"},
		{"Call the electrician", ""},
		{"Site: write the privacy page", ""}, // the words every task of a project has say nothing
		{"Phase 3: move the settings", ""},
		{"Passport photo for Marta", ""},
	} {
		got := similarOpen(all, tasks.Task{ID: "t-20261224-ffffff", Title: c.title, Status: tasks.Todo})
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) == 0 || got[0].Title != c.want) {
			t.Errorf("%q is taken for %v, want %q", c.title, got, c.want)
		}
	}
	// the task itself, and the parts of one task, are not the same work twice
	whole := all[0]
	if got := similarOpen(all, whole); len(got) > 0 {
		t.Errorf("a task is similar to itself: %v", got)
	}
	a, b := tasks.Task{ID: "t-1", Title: "Check the backup of the site", Parent: "t-9"}, tasks.Task{ID: "t-2", Title: "Check the backup of the shop", Parent: "t-9"}
	if got := similarOpen([]tasks.Task{a, b}, a); len(got) > 0 {
		t.Errorf("two parts of one task are taken for the same: %v", got)
	}
}

func TestSavingATaskNamesTheOpenOnesThatLookLikeIt(t *testing.T) {
	s := newRig(t, nil).session(t)
	old := mustCall(t, s, "tasks_save", map[string]any{"title": "Renew the passport"})
	if old["similar_open"] != nil {
		t.Errorf("the first task is similar to something: %v", old)
	}
	mustCall(t, s, "tasks_save", map[string]any{"title": "Water the plants"})
	twin := mustCall(t, s, "tasks_save", map[string]any{"title": "Renew my passport", "due": "2027-01-15"})
	if said := fmt.Sprint(twin["similar_open"]); !strings.Contains(said, old["id"].(string)) || strings.Contains(said, "plants") {
		t.Fatalf("the twin is not named: %v", twin)
	}
	if hint, _ := twin["similar_hint"].(string); !strings.Contains(hint, "dropped") {
		t.Errorf("nothing says what to do: %q", hint)
	}
	// a change says nothing again, a closing says what is still open
	if out := mustCall(t, s, "tasks_save", map[string]any{"id": twin["id"], "log": "form filled in"}); out["similar_open"] != nil {
		t.Errorf("a change names the twin again: %v", out)
	}
	done := mustCall(t, s, "tasks_save", map[string]any{"id": twin["id"], "status": "done"})
	if hint, _ := done["similar_hint"].(string); !strings.Contains(fmt.Sprint(done["similar_open"]), old["id"].(string)) || !strings.Contains(hint, "still open") {
		t.Errorf("the closing does not name the twin: %v", done)
	}
	if out := mustCall(t, s, "tasks_save", map[string]any{"id": old["id"], "status": "done"}); out["similar_open"] != nil {
		t.Errorf("a closed task is still named: %v", out)
	}
}

// The task is saved when the notice is made: whatever happens to the notice, the answer is the save's.
func TestANoticeThatCannotBeMadeNeverFailsTheSave(t *testing.T) {
	r := newRig(t, nil)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	saved := &tasks.SaveAnswer{ID: "t-20261224-abcdef", Title: "Renew the passport", Added: "Renew the passport"}
	if got := r.srv.withSimilar(gone, saved); got != any(saved) {
		t.Errorf("with no list to read the answer is %v", got)
	}
}
