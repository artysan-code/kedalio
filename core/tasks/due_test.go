package tasks

import (
	"strings"
	"testing"
)

// The feed lists the owner's own tasks by the same rule as OtherOf: a task for, assigned to or waiting on someone else
// is not in it.
func TestOpenDueLeavesOutOtherPeoplesTasks(t *testing.T) {
	b := newBook(t)
	mine := mustAdd(t, b, Input{Title: "mine", Due: S("2026-11-01")})
	own := mustAdd(t, b, Input{Title: "assigned to me", Due: S("2026-11-02"), AssignedTo: S("alice")})
	mustAdd(t, b, Input{Title: "for bob", Due: S("2026-11-03"), For: S("bob")})
	mustAdd(t, b, Input{Title: "assigned to bob", Due: S("2026-11-04"), AssignedTo: S("bob")})
	mustAdd(t, b, Input{Title: "waits on bob", Due: S("2026-11-05"), Status: Waiting, WaitingOn: S("bob")})
	mustAdd(t, b, Input{Title: "undated"})
	closed := mustAdd(t, b, Input{Title: "closed", Due: S("2026-11-06")})
	mustUpdate(t, b, closed.ID, Input{Status: Done})

	got, err := b.OpenDue(ctx, "2026-10-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	eq(t, strings.Join(ids, ","), mine.ID+","+own.ID)
}

// A task waiting for the owner's confirmation is not in the calendar feed: the calendar is not read by a model that
// knows to doubt it.
func TestOpenDueLeavesOutTasksWaitingForConfirmation(t *testing.T) {
	b := newBook(t)
	mine := mustAdd(t, b, Input{Title: "mine", Due: S("2026-11-01")})
	mustAdd(t, b, Input{Title: "from the cloud", Due: S("2026-11-02"), Labels: &[]string{ToConfirm}})
	got, err := b.OpenDue(ctx, "2026-10-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(got), 1)
	eq(t, got[0].ID, mine.ID)
}

// The feed is text in a calendar, with no room for the whole mark.
func TestOpenDueSaysATitleIsFromTheWeb(t *testing.T) {
	b := newBook(t)
	mustAdd(t, b, Input{Title: "from the cloud", Due: S("2026-11-02"), Labels: &[]string{WebWords}})
	got, err := b.OpenDue(ctx, "2026-10-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, len(got), 1)
	eq(t, got[0].Title, "from the cloud (from the web)")
}
