package tasks

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"kedalio/protocol"
)

// A day that does not exist, 30 February, is refused where it is given…
func TestADayThatDoesNotExistIsRefused(t *testing.T) {
	b := newBook(t)
	for _, in := range []Input{{Title: "x", WaitingOn: S("2026-02-30")}, {Title: "x", Due: S("2026-02-30")}, {Title: "x", Snooze: S("2026-13-01")}} {
		if x, err := b.Add(ctx, in); err == nil {
			t.Errorf("saved %+v", x)
		}
	}
}

// …and stops nothing where a page already holds one: written by a release that took it, by a hand in another editor or
// brought by an import. Every way of reading the tasks goes on, and tells the others.
func TestAPageWithADayThatDoesNotExistStopsNothing(t *testing.T) {
	b := newBook(t)
	good := mustAdd(t, b, Input{Title: "late", Due: S("2026-01-02")})
	days := []string{"2026-02-30", "2026-13-45", "0000-00-00", "9999-12-31", "2026-02-29", "10000-01-01", "yesterday", "-1", ""}
	r := rand.New(rand.NewSource(5))
	day := func() string { return days[r.Intn(len(days))] }
	var ids []string
	for i := range 120 {
		id := fmt.Sprintf("t-20261001-%06x", i)
		ids = append(ids, id)
		status := []string{"todo", "doing", "waiting", "done"}[r.Intn(4)]
		page := fmt.Sprintf("---\nid: %s\nkind: task\ntitle: \"n %d\"\nstatus: %s\ndue: %s\nrepeat: %s\nsnooze: %s\nsnoozed_at: %s\ncreated: %s\nupdated: %s\ndone: %s\n---\n\nnotes\n\n## Relations\n\n- waiting_on %s\n",
			id, i, status, day(), []string{"", "FREQ=WEEKLY;INTERVAL=999", "FREQ=MONTHLY;BYDAY=5FR", "monthly", "FREQ=YEARLY"}[r.Intn(5)], day(), day(), day(), day(), day(), day())
		if _, err := b.Store.Write(ctx, "tasks/"+id+".md", page, "test"); err != nil {
			t.Fatal(err)
		}
	}
	for _, now := range []string{"2026-10-26T10:00:00", "2027-03-01T00:00:00"} {
		b.clockAt(now)
		brief := must(b.BriefFor(ctx, "", ""))
		if !strings.Contains(fmt.Sprint(brief), "late") {
			t.Error("the brief lost the good task")
		}
		must(b.StalledNow(ctx, b.now()))
		for _, by := range []string{"due-week", "day", "status", "person", "for", "about", "project"} {
			v := must(ParseView("x", "---\nstatus: all\ngroup_by: "+by+"\n---\n\n# X\n"))
			must(b.RunView(ctx, v, b.now()))
		}
		must(b.ListOf(ctx, protocol.TasksList{Stalled: true}))
	}
	for _, id := range ids {
		must(b.GetOf(ctx, protocol.TasksGet{ID: id}))
		if _, err := b.Update(ctx, id, Input{Status: Done}, ""); err != nil {
			var no *RefusedError
			if !errors.As(err, &no) {
				t.Errorf("closing %s: %v", id, err)
			}
		}
	}
	must(b.Update(ctx, good.ID, Input{Status: Done}, ""))
}

// A view that is not there is the caller's to correct: it is told which there are.
func TestAViewThatIsNotThereIsARefusal(t *testing.T) {
	_, err := newBook(t).ViewOf(ctx, "nowhere")
	var no *RefusedError
	if !errors.As(err, &no) || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("%T %v", err, err)
	}
}

func TestAListOfACallHasALimit(t *testing.T) {
	b := newBook(t)
	names := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("step %d", i)
		}
		return out
	}
	many := names(maxItems + 1)
	for what, s := range map[string]protocol.TasksSave{
		"about": {Title: "x", About: &many}, "related": {Title: "x", Related: &many}, "steps_add": {Title: "x", StepsAdd: many},
	} {
		var no *RefusedError
		if _, err := b.Save(ctx, s); !errors.As(err, &no) || !strings.Contains(err.Error(), what) {
			t.Errorf("%s: %v", what, err)
		}
	}
	must(b.Save(ctx, protocol.TasksSave{Title: "x", StepsAdd: names(maxItems)}))
}

// A title is a line of every list: whatever breaks a line is a space in it.
func TestATitleIsOneLine(t *testing.T) {
	b := newBook(t)
	x := mustAdd(t, b, Input{Title: "one\u2028two\u0085three\vfour\r\nfive"})
	if x.Title != "one two three four five" {
		t.Errorf("%q", x.Title)
	}
	if _, err := b.Add(ctx, Input{Title: "x", Ref: S("one\u2028two")}); err == nil {
		t.Error("a ref of two lines was taken")
	}
}
