package mcp

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// fullPage is a page as long as the rules let one be, 880 words of everyday Italian, its lines marked by who.
func fullPage(who string) string {
	page := "# " + who + "\n\nLa pagina di " + who + ".\n\n"
	for i := range 54 {
		page += fmt.Sprintf("- %s %d: il martedì porta il pane fresco al negozio prima delle otto. (2026-02-03)\n", who, i)
	}
	return page + "- " + who + " ultima: la consegna si fa il venerdì. (2026-11-05)\n"
}

// The owner's page is the last to be cut: with a full page, a full project page and twenty open tasks, the project's page
// and the list of the other pages give way and the start still fits.
func TestTheOwnersFullPageComesWholeAndTheStartStillFits(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	seedPage(t, r, "me/about-me.md", fullPage("Alice"))
	seedPage(t, r, "projects/work/tern-shop.md", fullPage("Tern"))
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/tern-shop", "name": "work/tern-shop"})
	for i := range 20 {
		mustCall(t, s, "tasks_save", map[string]any{"title": fmt.Sprintf("Sistemare il menù della bottega, parte %d", i), "project": "work/tern-shop", "due": "2099-01-01"})
	}
	text, err := r.srv.SessionText(ctx, "/home/alice/work/tern-shop")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d characters", utf8.RuneCountInString(text))
	if utf8.RuneCountInString(text) > maxSessionText {
		t.Errorf("%d characters, at most %d:\n%s", utf8.RuneCountInString(text), maxSessionText, text)
	}
	for i := range 54 {
		if !strings.Contains(text, fmt.Sprintf("- Alice %d:", i)) {
			t.Fatalf("line %d of the owner's page is cut:\n%s", i, text)
		}
	}
	for _, want := range []string{"Alice ultima", "Tern ultima", "lines are missing here", "Sistemare il menù"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing:\n%s", want, text)
		}
	}
}

// Where even that is too long the owner's page is cut after all, last: a hook that says more is shown only in part, and
// the page would go with it.
func TestTheOwnersPageIsCutLastOfAllWhenTheStartCannotFitOtherwise(t *testing.T) {
	r := newOpsRig(t)
	page := "# Alice\n\nAlice, who makes web shops.\n\n- Never more than three options at a time. (2026-01-02)\n" +
		strings.Repeat("- internationalisation responsibilities notwithstanding misunderstandings characteristically. (2026-02-03)\n", 120)
	seedPage(t, r, "me/about-me.md", page)
	text, err := r.srv.SessionText(ctx, "")
	if err != nil || utf8.RuneCountInString(text) > maxSessionText || !strings.Contains(text, "three options") {
		t.Errorf("%v, %d characters:\n%s", err, utf8.RuneCountInString(text), text)
	}
}
