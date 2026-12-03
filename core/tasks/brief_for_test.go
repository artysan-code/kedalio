package tasks

import (
	"encoding/json"
	"testing"
)

func TestInProjectIsThePathOrWhatIsBelowIt(t *testing.T) {
	for of, want := range map[string]bool{"work/a": true, "work/a/x": true, "work/ab": false, "work": false, "": false} {
		if got := InProject("work/a", of); got != want {
			t.Errorf("InProject(work/a, %q) = %v", of, got)
		}
	}
}

func TestBriefForReadsAPastDayFromItsStart(t *testing.T) {
	b := newBook(t) // today is 2026-10-26
	mustAdd(t, b, Input{Title: "Due yesterday", Due: S("2026-10-25")})
	overdue := func(day string) int { return len(must(b.BriefFor(ctx, "", day)).Overdue) }
	if n := overdue("2026-10-25"); n != 0 {
		t.Errorf("seen from its own day it is overdue: %d", n)
	}
	if n := overdue("2026-10-26"); n != 1 {
		t.Errorf("seen from today it is not overdue: %d", n)
	}
	a := must(b.BriefFor(ctx, "", "2026-10-25"))
	if a.Today != "2026-10-25" || len(a.LaterToday) != 1 {
		t.Errorf("answer = %+v", a)
	}
}

func TestBriefForWithNothingAnswersAsBriefOf(t *testing.T) {
	f := fixture(t)
	old, _ := json.Marshal(must(f.b.BriefOf(ctx)))
	for _, day := range []string{"", "2026-10-26"} {
		got, _ := json.Marshal(must(f.b.BriefFor(ctx, "", day)))
		if string(got) != string(old) {
			t.Errorf("day %q: %s != %s", day, got, old)
		}
	}
}
