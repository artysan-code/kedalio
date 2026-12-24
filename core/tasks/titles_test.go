package tasks

import "testing"

func TestOpenTitlesAreTheOpenTasksOfTheIndex(t *testing.T) {
	b := newBook(t)
	one := mustAdd(t, b, Input{Title: "Renew the passport", Due: S("2027-01-15"), Time: S("09:00"), Project: S("home")})
	web := mustAdd(t, b, Input{Title: "Call the plumber", Labels: &[]string{ToConfirm}})
	gone := mustAdd(t, b, Input{Title: "Buy the paint"})
	mustUpdate(t, b, gone.ID, Input{Status: Dropped})
	got := must(b.OpenTitles(ctx))
	if len(got) != 2 {
		t.Fatalf("OpenTitles = %+v", got)
	}
	for _, x := range got {
		switch {
		case x == Titled{ID: one.ID, Title: "Renew the passport", Project: "home", Due: "2027-01-15", Time: "09:00"}:
		case x == Titled{ID: web.ID, Title: "Call the plumber", Unconfirmed: true}:
		default:
			t.Errorf("%+v", x)
		}
	}
	if got := must(b.ProjectNames(ctx)); len(got) != 1 || got[0] != "home" {
		t.Errorf("ProjectNames = %v", got)
	}
}
