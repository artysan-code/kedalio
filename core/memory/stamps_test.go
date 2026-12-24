package memory

import (
	"strings"
	"testing"
)

func TestSetStampsSetsThePageAndItsCurrentRevision(t *testing.T) {
	s, _ := recallStore(t)
	write(t, s, "notes/a.md", pageOf("A", "text"))
	if err := s.SetStamps(ctx, "notes/a.md", "2025-03-04T05:06:07Z", "2026-01-02T03:04:05.678Z", "bob"); err != nil {
		t.Fatal(err)
	}
	var c, u, by, at, rby string
	if err := s.db.QueryRowContext(ctx, "select created, updated, by from docs where path = 'notes/a.md'").Scan(&c, &u, &by); err != nil {
		t.Fatal(err)
	}
	if c != "2025-03-04T05:06:07.000Z" || u != "2026-01-02T03:04:05.678Z" || by != "bob" {
		t.Errorf("docs: %s %s %s", c, u, by)
	}
	if err := s.db.QueryRowContext(ctx, "select at, by from revisions where path = 'notes/a.md' and rev = 1").Scan(&at, &rby); err != nil {
		t.Fatal(err)
	}
	if at != u || rby != "bob" {
		t.Errorf("revision: %s %s", at, rby)
	}
}

func TestSetStampsPartialEntriesChangeOnlyWhatIsGiven(t *testing.T) {
	s, _ := recallStore(t)
	write(t, s, "notes/a.md", pageOf("A", "text"))
	var c0, u0 string
	if err := s.db.QueryRowContext(ctx, "select created, updated from docs where path = 'notes/a.md'").Scan(&c0, &u0); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStamps(ctx, "notes/a.md", "2025-03-04T05:06:07Z", "", ""); err != nil {
		t.Fatal(err)
	}
	var c, u, by string
	if err := s.db.QueryRowContext(ctx, "select created, updated, by from docs where path = 'notes/a.md'").Scan(&c, &u, &by); err != nil {
		t.Fatal(err)
	}
	if c != "2025-03-04T05:06:07.000Z" || u != u0 || by != "t" {
		t.Errorf("only created: %s %s %s", c, u, by)
	}
	if err := s.SetStamps(ctx, "notes/a.md", "", "", "carol"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "select created, updated, by from docs where path = 'notes/a.md'").Scan(&c, &u, &by); err != nil {
		t.Fatal(err)
	}
	if c != "2025-03-04T05:06:07.000Z" || u != u0 || by != "carol" {
		t.Errorf("only by: %s %s %s", c, u, by)
	}
}

func TestSetStampsRefusesAMissingPageAndBadDates(t *testing.T) {
	s, _ := recallStore(t)
	write(t, s, "notes/a.md", pageOf("A", "text"))
	if err := s.SetStamps(ctx, "notes/none.md", "2025-03-04T05:06:07Z", "", "bob"); err == nil || !strings.Contains(err.Error(), "no such page") {
		t.Errorf("missing page: %v", err)
	}
	if err := s.SetStamps(ctx, "notes/a.md", "2026-01-02T00:00:00Z", "2025-01-02T00:00:00Z", ""); err == nil {
		t.Error("created after updated was accepted")
	}
	if err := s.SetStamps(ctx, "notes/a.md", "", "2999-01-01T00:00:00Z", ""); err == nil {
		t.Error("a date far in the future was accepted")
	}
}

// An export holds one author for a page, and a web chat's page has lines of more than one: signed whole by the web, the
// lines written at home would be the web's to take out. The page still says who wrote it last.
func TestSetStampsLeavesTheLinesOfAWebPageToTheImporter(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "web/a.web.md", "# A (from the web)\n\nSaid in web chats.\n\n- One.\n", "alice"))
	if err := s.SetStamps(ctx, "web/a.web.md", "", "", "oauth:Claude [cloud]"); err != nil {
		t.Fatal(err)
	}
	if by := must(s.AuthorsOf(ctx, []string{"web/a.web.md"}))["web/a.web.md"]; by != "oauth:Claude [cloud]" {
		t.Errorf("the page is by %q", by)
	}
	for _, l := range must(s.LineAuthors(ctx, "web/a.web.md")).Lines {
		if l.By != "alice" {
			t.Errorf("%q is by %q", l.Text, l.By)
		}
	}
}
