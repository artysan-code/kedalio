package tasks

import (
	"reflect"
	"testing"
)

func idsOf(rs []Reminder) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

func TestRemindersOfAPage(t *testing.T) {
	b := newBook(t) // today is 2026-10-26
	open := mustAdd(t, b, Input{Title: "Open", About: L("projects/invoice-tool")})
	late := mustAdd(t, b, Input{Title: "Late", Due: S("2026-10-20"), About: L("projects/invoice-tool")})
	soon := mustAdd(t, b, Input{Title: "Soon", Due: S("2026-11-02"), Status: Waiting, WaitingOn: S("2026-11-02"), About: L("projects/invoice-tool")})
	done := mustAdd(t, b, Input{Title: "Done", About: L("projects/invoice-tool")})
	mustUpdate(t, b, done.ID, Input{Status: Done})
	snoozed := mustAdd(t, b, Input{Title: "Snoozed", Snooze: S("2026-11-30"), About: L("projects/invoice-tool")})
	other := mustAdd(t, b, Input{Title: "Other", About: L("projects/garden")})
	_, _ = snoozed, other

	got, err := b.Reminders(ctx, []string{"projects/invoice-tool.md"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	// the due ones first, the overdue before the later; then the ones without a day by id; closed, snoozed and others out
	if want := []string{late.ID, soon.ID, open.ID}; !reflect.DeepEqual(idsOf(got), want) {
		t.Fatalf("got %v, want %v", idsOf(got), want)
	}
	if got[0].Due != "2026-10-20" || got[0].Status != "todo" || got[0].Title != "Late" ||
		!reflect.DeepEqual(got[0].About, []string{"projects/invoice-tool"}) {
		t.Fatalf("fields: %+v", got[0])
	}
}

func TestRemindersAtMostAndNone(t *testing.T) {
	b := newBook(t)
	for range 5 {
		mustAdd(t, b, Input{Title: "Open", About: L("notes/x")})
	}
	got, err := b.Reminders(ctx, []string{"notes/x.md"}, 3)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %d, %v; want 3", len(got), err)
	}
	for _, pages := range [][]string{nil, {"notes/unrelated.md"}} {
		if got, err := b.Reminders(ctx, pages, 3); err != nil || got != nil {
			t.Fatalf("pages %v: got %v, %v; want none", pages, got, err)
		}
	}
}

func TestRemindersSkipTasksAlreadyAnswered(t *testing.T) {
	b := newBook(t)
	plain := mustAdd(t, b, Input{Title: "Plain", About: L("notes/x")})
	dueToday := mustAdd(t, b, Input{Title: "Today", Due: S("2026-10-26"), About: L("notes/x")})
	later := mustAdd(t, b, Input{Title: "Later", Due: S("2026-11-26"), About: L("notes/x")})
	pages := []string{"notes/x.md", "tasks/" + plain.ID + ".md", "tasks/" + dueToday.ID + ".md", "tasks/" + later.ID + ".md"}
	got, err := b.Reminders(ctx, pages, 3)
	if err != nil {
		t.Fatal(err)
	}
	// a task the answer already shows comes back only when its day is here
	if want := []string{dueToday.ID}; !reflect.DeepEqual(idsOf(got), want) {
		t.Fatalf("got %v, want %v", idsOf(got), want)
	}
}

func TestRemindersSnoozeEndsOnActivity(t *testing.T) {
	b := newBook(t)
	tk := mustAdd(t, b, Input{Title: "Looked at", About: L("notes/x")})
	b.clockAt("2026-10-26T11:00:00")
	mustUpdate(t, b, tk.ID, Input{Snooze: S("2026-11-30")})
	if got, _ := b.Reminders(ctx, []string{"notes/x.md"}, 3); len(got) != 0 {
		t.Fatalf("snoozed task came back: %v", got)
	}
	b.clockAt("2026-10-26T12:00:00")
	mustUpdate(t, b, tk.ID, Input{Title: "Looked at again"})
	if got, _ := b.Reminders(ctx, []string{"notes/x.md"}, 3); len(got) != 1 {
		t.Fatalf("a snooze ends on a later write: %v", got)
	}
}
