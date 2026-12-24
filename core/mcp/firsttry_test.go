package mcp

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// What an assistant sends at the first try, taken from the refusals of a month of real use: what the server can work out
// by itself it takes, and a refusal hands over what the second try needs.

func firstIssue(t *testing.T, out map[string]any) (field, problem, fix string) {
	t.Helper()
	list, _ := out["errors"].([]any)
	if len(list) == 0 {
		t.Fatalf("no errors in %v", out)
	}
	m, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("the error is not an issue: %v", list[0])
	}
	return m["field"].(string), m["problem"].(string), m["fix"].(string)
}

func TestTasksListTakesOpenAsAStatusAndAllAsAGroup(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Call the plumber"})
	gone := mustCall(t, s, "tasks_save", map[string]any{"title": "Buy the paint"})
	mustCall(t, s, "tasks_save", map[string]any{"id": gone["id"], "status": "done"})
	for _, c := range []struct {
		args map[string]any
		want float64
	}{
		{map[string]any{}, 1},
		{map[string]any{"status": "open"}, 1},
		{map[string]any{"group": "all"}, 2},
		{map[string]any{"status": "all"}, 2},
		{map[string]any{"status": "open", "group": "closed"}, 1}, // a group given decides
	} {
		if got := mustCall(t, s, "tasks_list", c.args); got["count"] != c.want {
			t.Errorf("tasks_list %v = %v, want %v", c.args, got["count"], c.want)
		}
	}
	if got := mustCall(t, s, "tasks_list", map[string]any{"status": "open", "group": "closed"}); fmt.Sprint(got) == "" || !strings.Contains(fmt.Sprint(got), "Buy the paint") {
		t.Errorf("the group did not decide: %v", got)
	}
}

func TestACardNeedsItsRevOnlyWhenItIsReplaced(t *testing.T) {
	s := newRig(t, nil).session(t)
	card := func(op string, more map[string]any) (map[string]any, bool) {
		args := map[string]any{"op": op, "card": "site"}
		for k, v := range more {
			args[k] = v
		}
		return call(t, s, "memory_write", args)
	}
	// nothing is there to lose: the first card needs no rev
	if out, failed := card("write", map[string]any{"body": "# Site\n\nThe site.\n\n## Next\n\nThe menu.\n"}); failed || out["rev"] != 1.0 {
		t.Fatalf("a new card with no base_rev = %v", out)
	}
	// an edit names the passage it changes, found once in the card as it is now
	if out, failed := card("edit", map[string]any{"find": "The menu.", "replace": "The photos."}); failed || out["rev"] != 2.0 {
		t.Fatalf("an edit with no base_rev = %v", out)
	}
	if out, failed := card("edit", map[string]any{"find": "The photos.", "replace": "The map.", "base_rev": 1}); !failed {
		t.Errorf("an edit from an old rev = %v", out)
	}
	// a replace that never read the card would drop what is in it: refused, with the card to fold the change into
	out, failed := card("write", map[string]any{"body": "# Site\n\nAnother text.\n"})
	if !failed {
		t.Fatalf("a replace with no base_rev = %v", out)
	}
	if field, _, fix := firstIssue(t, out); field != "base_rev" || !strings.Contains(fix, "base_rev 2") || !strings.Contains(fix, "The photos.") {
		t.Errorf("the refusal does not carry the card: %q", fix)
	}
}

func TestAPageGetsTheTitleItsPathSays(t *testing.T) {
	s := newRig(t, nil).session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/carol-rossi.md", "body": "Carol is a friend from the choir.\n"})
	if got := mustCall(t, s, "memory_read", map[string]any{"path": "people/carol-rossi.md"}); !strings.Contains(got["body"].(string), "# Carol rossi\n\nCarol is a friend from the choir.") {
		t.Errorf("body = %q", got["body"])
	}
	// the title the page has is kept, and so is its front matter
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/dan.md", "body": "---\naka: [Danny]\n---\n\n# Dan Verdi\n\nA colleague.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/dan.md", "base_rev": 1, "body": "---\naka: [Danny]\n---\n\nA former colleague.\n"})
	if got := mustCall(t, s, "memory_read", map[string]any{"path": "people/dan.md"}); got["title"] != "Dan Verdi" || !strings.Contains(got["body"].(string), "aka: [Danny]") {
		t.Errorf("page = %v", got)
	}
	// what no path says is still asked for
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "people/eve.md", "body": "- a list\n- and no sentence\n"}); out["refused"] != true {
		t.Errorf("a page with no sentence = %v", out)
	}
}

func TestALittleOverTheLimitIsTakenAndSaid(t *testing.T) {
	s := newRig(t, nil).session(t)
	body := func(n int) string {
		return "# Site\n\nThe site.\n\n" + strings.TrimSpace(strings.Repeat("word ", n-3)) + "\n"
	}
	out := mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "site", "body": body(150), "base_rev": 0})
	if out["note"] != nil {
		t.Errorf("a card at the limit carries a note: %v", out)
	}
	out = mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "site", "body": body(160), "base_rev": 1})
	if note, _ := out["note"].(string); !strings.Contains(note, "160 words") || !strings.Contains(note, "150") {
		t.Errorf("a card a little over = %v", out)
	}
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "card": "site", "body": body(166), "base_rev": 2}); !failed || !strings.Contains(fmt.Sprint(out), "150") {
		t.Errorf("a card well over = %v", out)
	}
	out = mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/long.md", "body": body(870)})
	if note, _ := out["note"].(string); !strings.Contains(note, "870 words") || !strings.Contains(note, "800") {
		t.Errorf("a page a little over = %v", out)
	}
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/longer.md", "body": body(881)}); out["refused"] != true || !strings.Contains(fmt.Sprint(out), "at most 800") {
		t.Errorf("a page well over = %v", out)
	}
}

func TestADayInWordsIsAnsweredWithTheDayItIs(t *testing.T) {
	s := newRig(t, nil).session(t)
	now := time.Now().UTC()
	for _, args := range []map[string]any{{"title": "Buy flour", "due": "tomorrow"}, {"title": "Buy flour", "snooze": "next week"}} {
		out, failed := call(t, s, "tasks_save", args)
		if !failed {
			t.Fatalf("tasks_save %v = %v", args, out)
		}
		if _, _, fix := firstIssue(t, out); !strings.Contains(fix, now.Format("2006-01-02")) || !strings.Contains(fix, now.Weekday().String()) {
			t.Errorf("%v: the fix does not say what day it is: %q", args, fix)
		}
	}
}

func TestATaskThatIsNotThereSendsToAToolThatListsThem(t *testing.T) {
	s := newRig(t, nil).session(t)
	out, _ := call(t, s, "tasks_save", map[string]any{"id": "t-20261224-ffffff", "status": "done"})
	if _, _, fix := firstIssue(t, out); !strings.Contains(fix, "tasks_list") || strings.Contains(fix, "no id") {
		t.Errorf("fix = %q: tasks_get cannot be called with no id", fix)
	}
}

// An argument the tool does not have was dropped in silence, and the answer said the call went well: what it carried was
// lost and nobody knew. The call still runs, since a client may add an argument the model does not know of.
func TestAnArgumentTheToolDoesNotHaveIsNamedInTheAnswer(t *testing.T) {
	s := newRig(t, nil).session(t)
	for _, c := range []struct {
		tool    string
		args    map[string]any
		name    string
		instead string
		refused bool
	}{
		{"tasks_save", map[string]any{"title": "Buy flour", "description": "five kilos"}, "description", "notes", false},
		{"tasks_save", map[string]any{"title": "Buy eggs", "due_date": "2027-01-01"}, "due_date", "due", false},
		{"tasks_save", map[string]any{"description": "five kilos"}, "description", "notes", true},
		{"memory_write", map[string]any{"op": "remember", "text": "Likes tea", "subject": "me"}, "subject", "about", false},
		{"memory_write", map[string]any{"op": "write", "path": "a/b.md", "content": "# B\n\nA page.\n"}, "content", "body", true},
		{"tasks_list", map[string]any{"query": "flour"}, "query", "text", false},
		{"memory_list", map[string]any{"path": "people", "limit": 5000}, "path", "folder", true},
	} {
		out, failed := call(t, s, c.tool, c.args)
		if failed != c.refused {
			t.Errorf("%s %v = %v", c.tool, c.args, out)
			continue
		}
		list, _ := out["ignored"].([]any)
		if c.refused {
			list, _ = out["errors"].([]any)
		}
		said := fmt.Sprint(list)
		if !strings.Contains(said, "field:"+c.name) || !strings.Contains(said, "not an argument of "+c.tool) || !strings.Contains(said, c.instead) {
			t.Errorf("%s %v: %s", c.tool, c.args, said)
		}
	}
	if out := mustCall(t, s, "tasks_list", map[string]any{"text": "flour", "wait_for_previous": true}); out["ignored"] != nil || out["count"] != 1.0 {
		t.Errorf("an argument the client added is the model's fault: %v", out)
	}
	if got := withIgnored("{}", []issue{{"a", "b", "c"}}); got != `{"ignored":[{"field":"a","problem":"b","fix":"c"}]}` {
		t.Errorf("an empty answer = %s", got)
	}
}

// The decoder takes an argument in any case, and the checks before it read the name as the schema has it: «AS_OF» passed
// a switch that was off, and «Title» was used by a call whose answer said that it was not.
func TestAnArgumentInAnotherCaseIsTheSameArgument(t *testing.T) {
	s := newRig(t, nil).session(t)
	out := mustCall(t, s, "tasks_save", map[string]any{"Title": "Buy flour", "DUE": "2027-01-15"})
	if out["title"] != "Buy flour" || out["ignored"] != nil {
		t.Errorf("tasks_save Title = %v", out)
	}
	if out, failed := call(t, s, "tasks_save", map[string]any{"Title": "Buy eggs", "Priority": 9}); !failed || !strings.Contains(fmt.Sprint(out), "priority") {
		t.Errorf("a wrong value under another case passed the check: %v", out)
	}
	if out, failed := call(t, s, "memory_recall", map[string]any{"query": "x", "AS_OF": "2026-01-01"}); !failed || !strings.Contains(fmt.Sprint(out), "asof is off") {
		t.Errorf("a switch that is off was passed by: %v", out)
	}
	// given twice, the one the schema has is taken and the other is said to be left out
	out = mustCall(t, s, "tasks_save", map[string]any{"title": "Buy milk", "TITLE": "Buy wine"})
	if out["title"] != "Buy milk" || !strings.Contains(fmt.Sprint(out["ignored"]), "TITLE") {
		t.Errorf("two titles = %v", out)
	}
}

func TestACardThatGoesStraightToItsSectionsIsTaken(t *testing.T) {
	s := newRig(t, nil).session(t)
	for i, body := range []string{"## Last time\n\nThe form works.\n\n## Next\n\nThe photos.\n", "# Bakery\n\n## Next\n\nThe photos.\n", "# Bakery\n\n- the photos\n"} {
		out := mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/bakery", "base_rev": i, "body": body})
		if out["written"] == nil {
			t.Fatalf("card %d = %v", i, out)
		}
		if got := mustCall(t, s, "memory_read", map[string]any{"card": "work/bakery"}); !strings.Contains(got["body"].(string), "# Bakery\n\nwork/bakery\n\n") {
			t.Errorf("card %d: %q", i, got["body"])
		}
	}
	// a sentence of its own is kept
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/bakery", "base_rev": 3, "body": "# Bakery\n\nThe site of the bakery.\n\n## Next\n\nThe photos.\n"})
	if got := mustCall(t, s, "memory_read", map[string]any{"card": "work/bakery"}); !strings.Contains(got["body"].(string), "# Bakery\n\nThe site of the bakery.\n\n## Next") {
		t.Errorf("body = %q", got["body"])
	}
}
