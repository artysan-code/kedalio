package mcp

import (
	"context"
	"slices"
	"strings"
	"testing"

	"kedalio/core/features"
)

// remindersRig has the real registry (the reminders switch among it), a page about invoices and tasks about it.
func remindersRig(t *testing.T) (*rig, *features.Store) {
	t.Helper()
	r, st := featureRig(t, false)
	st.Registry = features.Registry
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/invoice-tool.md", "base_rev": 0,
		"body": "# Invoice tool\n\nThe studio's program that writes invoices.\n\nIt sends each invoice as a PDF to the client.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/espresso.md", "base_rev": 0,
		"body": "# Espresso\n\nHow the owner takes coffee.\n\nStrong espresso, no sugar, in the morning.\n"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Check the PDF layout", "due": "2020-01-01", "about": []string{"projects/invoice-tool"}})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Buy a grinder", "due": "2020-01-01", "about": []string{"notes/espresso"}})
	return r, st
}

func TestRemindersComeBackOnlyWhileOnAndOnlyForTheSubject(t *testing.T) {
	r, st := remindersRig(t)
	s := r.session(t)
	ask := func(q string) map[string]any { return mustCall(t, s, "memory_recall", map[string]any{"query": q}) }

	off := ask("invoice tool")
	if _, has := off["reminders"]; has || len(off["pages"].([]any)) == 0 {
		t.Fatalf("off: %v", off)
	}
	if err := st.SetOn(ctx, "reminders", true); err != nil {
		t.Fatal(err)
	}
	on := ask("invoice tool")
	rs, _ := on["reminders"].([]any)
	if len(rs) != 1 || rs[0].(map[string]any)["title"] != "Check the PDF layout" {
		t.Fatalf("on: %v", on["reminders"])
	}
	// the answer is the same but for the key
	delete(on, "reminders")
	if !slices.Equal(pathsOf(on), pathsOf(off)) || on["tokens"] != off["tokens"] {
		t.Fatalf("pages changed:\n%v\n%v", on, off)
	}
	if un := ask("espresso"); len(un["reminders"].([]any)) != 1 || un["reminders"].([]any)[0].(map[string]any)["title"] != "Buy a grinder" {
		t.Fatalf("the other subject: %v", un["reminders"])
	}
	// a question about something else holds no key at all
	none := ask("quarterly tax calendar")
	if _, has := none["reminders"]; has {
		t.Fatalf("unrelated question: %v", none["reminders"])
	}
	// search mode is untouched
	found := mustCall(t, s, "memory_recall", map[string]any{"query": "invoice", "mode": "search"})
	if _, has := found["reminders"]; has {
		t.Fatalf("search: %v", found)
	}
}

func TestRemindersOnlyForACallerThatMayReadTasks(t *testing.T) {
	r, st := remindersRig(t)
	if err := st.SetOn(ctx, "reminders", true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*policy{cloudPolicy, ingestPolicy} {
		got := r.srv.remindersFor(withPolicy(p), "invoice tool", []recallPageOut{{Path: "projects/invoice-tool.md"}})
		want := p.may["tasks_list"] && p.may["tasks_get"]
		if (len(got) > 0) != want {
			t.Fatalf("%s: got %v, may read tasks %v", p.who, got, want)
		}
	}
}

func TestRemindersEntryOfTheRegistry(t *testing.T) {
	for _, f := range features.Registry {
		if f.Name == "reminders" {
			if f.Line == "" || !strings.Contains(f.Instruction, "reminders") {
				t.Fatalf("%+v", f)
			}
			return
		}
	}
	t.Fatal("reminders is not registered")
}

func pathsOf(out map[string]any) []string {
	var ps []string
	for _, p := range out["pages"].([]any) {
		ps = append(ps, p.(map[string]any)["path"].(string))
	}
	return ps
}

func withPolicy(p *policy) context.Context { return context.WithValue(ctx, policyKey{}, p) }
