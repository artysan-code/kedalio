package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"kedalio/core/tasks"
)

// Said to one assistant, asked of another: a thing to do is kept as a task, and a recall that looks in the pages alone
// answered «nothing», without a word on include_tasks, which only mode search read.
func TestARecallNamesTheOpenTaskItIsAskedAbout(t *testing.T) {
	s := newRig(t, nil).session(t)
	id := mustCall(t, s, "tasks_save", map[string]any{"title": "Rinnovare il passaporto", "due": "2027-01-15"})["id"].(string)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Comprare la vernice per il cancello"})
	long := mustCall(t, s, "tasks_save", map[string]any{"title": "Mandare a Paolo le misure della cucina nuova prima delle ferie"})["id"].(string)
	recall := func(args map[string]any) (open, notes string) {
		out := mustCall(t, s, "memory_recall", args)
		return fmt.Sprint(out["open_tasks"]), fmt.Sprint(out["notes"])
	}
	for _, args := range []map[string]any{{"query": "passaporto", "include_tasks": true}, {"query": "passaporto"},
		{"query": "Entro quando devo rinnovare i passaporti?"}} {
		open, notes := recall(args)
		if !strings.Contains(open, id+" Rinnovare il passaporto · 2027-01-15") || strings.Contains(open, "vernice") {
			t.Errorf("%v: open_tasks = %s", args, open)
		}
		if strings.Contains(notes, "written in") {
			t.Errorf("%v: it found the task and says to ask again: %s", args, notes)
		}
	}
	// one word is enough when it tells the task from the others, however long the title
	if open, _ := recall(map[string]any{"query": "cucina"}); !strings.Contains(open, long) {
		t.Errorf("open_tasks = %s", open)
	}
	// the option is never dropped in silence: with no task to name the answer says where to look
	if open, notes := recall(map[string]any{"query": "dentista", "include_tasks": true}); open != "<nil>" || !strings.Contains(notes, "tasks_list") {
		t.Errorf("open_tasks = %s, notes = %s", open, notes)
	}
	if open, notes := recall(map[string]any{"query": "dentista"}); open != "<nil>" || strings.Contains(notes, "open task") {
		t.Errorf("open_tasks = %s, notes = %s", open, notes)
	}
	// a closed task is not a thing to do
	mustCall(t, s, "tasks_save", map[string]any{"id": id, "status": "done"})
	if open, _ := recall(map[string]any{"query": "passaporto"}); open != "<nil>" {
		t.Errorf("a closed task is named: %s", open)
	}
}

func TestTheTasksOfARecallLeaveItsPagesAsTheyWere(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/bruno.md", "body": "# Bruno\n\nBruno is a friend from the climbing gym.\n\n- Allergic to walnuts.\n"})
	pages := func(q string) string {
		out := mustCall(t, s, "memory_recall", map[string]any{"query": q})
		b, _ := json.Marshal([]any{out["pages"], out["related"], out["documents"], out["tokens"]})
		return string(b)
	}
	was := pages("Bruno allergies")
	for _, title := range []string{"Give the tent back to Bruno before the summer", "Call Bruno", "Buy walnuts", "Paint the gym"} {
		mustCall(t, s, "tasks_save", map[string]any{"title": title})
	}
	if got := pages("Bruno allergies"); got != was {
		t.Errorf("the pages changed:\n%s\n%s", was, got)
	}
	// somebody who asks about a person is not handed every errand that names them
	if out := mustCall(t, s, "memory_recall", map[string]any{"query": "What is Bruno allergic to?"}); out["open_tasks"] != nil {
		t.Errorf("a question about a page names tasks: %v", out["open_tasks"])
	}
	if out := mustCall(t, s, "memory_recall", map[string]any{"query": "give the tent back to Bruno"}); !strings.Contains(fmt.Sprint(out["open_tasks"]), "tent") {
		t.Errorf("a question about a task does not name it: %v", out["open_tasks"])
	}
	// the core of the memory, with no question, has no tasks
	if out := mustCall(t, s, "memory_recall", map[string]any{}); out["open_tasks"] != nil {
		t.Errorf("no question names tasks: %v", out["open_tasks"])
	}
}

func TestTasksAboutNeedsWordsThatTellOneTaskFromTheOthers(t *testing.T) {
	var open []tasks.Titled
	for i := range 60 {
		open = append(open, tasks.Titled{ID: fmt.Sprintf("t-%02d", i), Title: fmt.Sprintf("Bakery: page %c%c of the site", 'a'+i%26, 'k'+i%7)})
	}
	open = append(open, tasks.Titled{ID: "t-x", Title: "Bakery: privacy page of the site"}, tasks.Titled{ID: "t-y", Title: "Pay the F24 of November"})
	for _, c := range []struct {
		question string
		least    float64
		want     string
	}{
		{"bakery", aboutTask, ""},                       // the word every task has
		{"the pages of the bakery site", aboutTask, ""}, // so have these
		{"What does the privacy page of the bakery site say?", aboutTask, "t-x"},
		{"f24", aboutTask, "t-y"},
		{"F24 payments", hintOfTask, "t-y"},
		{"holidays", hintOfTask, ""},
		{"what about the", hintOfTask, ""}, // no word that says anything
	} {
		got, all := tasksAbout(c.question, open, c.least)
		if all > crowd {
			got = nil // about what they have in common, not about one
		}
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) == 0 || got[0].ID != c.want) || len(got) > tasksNamed {
			t.Errorf("%q names %v, want %q", c.question, got, c.want)
		}
	}
}

func TestStemsHoldAWordWithItsEndings(t *testing.T) {
	for _, same := range [][]string{{"passaporto", "passaporti"}, {"mail", "mails"}, {"page", "pages"}, {"photo", "photos"}, {"fattura", "fatture"},
		{"libero", "liberi"}, {"invoice", "invoices"}, {"allergia", "allergico"}} {
		if stem(same[0]) != stem(same[1]) {
			t.Errorf("%v: %q and %q", same, stem(same[0]), stem(same[1]))
		}
	}
	for _, other := range [][]string{{"passport", "password"}, {"casa", "caso"}, {"cake", "cakewalk"}} {
		if stem(other[0]) == stem(other[1]) {
			t.Errorf("%v have one stem", other)
		}
	}
}

// Mode search wanted every word of the question in the task: a word more, or another ending, and the task was not found.
func TestASearchFindsATaskByMostOfItsWords(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Water the plants", "notes": "the passport is in the drawer beside them"})
	id := mustCall(t, s, "tasks_save", map[string]any{"title": "Renew the passport"})["id"].(string)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Buy the paint"})
	search := func(q string) []string {
		var out []string
		for _, x := range mustCall(t, s, "memory_recall", map[string]any{"query": q, "mode": "search", "include_tasks": true})["results"].([]any) {
			out = append(out, x.(map[string]any)["path"].(string))
		}
		return out
	}
	if got := search("passport renewal"); len(got) == 0 || got[0] != "tasks/"+id+".md" {
		t.Errorf("a word that is not there hides the task: %v", got)
	}
	// the one asked for comes before one that only mentions it, and one about something else does not come
	if got := search("passport"); len(got) != 2 || got[0] != "tasks/"+id+".md" {
		t.Errorf("passport = %v", got)
	}
	if got := search("drawer"); len(got) != 1 {
		t.Errorf("a word of the notes = %v", got)
	}
	out := mustCall(t, s, "memory_recall", map[string]any{"query": "holidays", "mode": "search", "include_tasks": true})
	if notes := fmt.Sprint(out["notes"]); len(out["results"].([]any)) != 0 || !strings.Contains(notes, "tasks_list") {
		t.Errorf("a search that found nothing = %v", out)
	}
}

// Asked back by whoever said it from the web: the task waits for the owner, and the line says so.
func TestARecallMarksATaskNobodyConfirmed(t *testing.T) {
	r := newRig(t, nil)
	if _, err := r.srv.cfg.Tasks.Add(ctx, tasks.Input{Title: "Return the library books", Labels: &[]string{tasks.ToConfirm}}); err != nil {
		t.Fatal(err)
	}
	out := mustCall(t, r.session(t), "memory_recall", map[string]any{"query": "library books"})
	if got := fmt.Sprint(out["open_tasks"]); !strings.Contains(got, "«Return the library books» · not confirmed by the owner") {
		t.Errorf("open_tasks = %s", got)
	}
}
