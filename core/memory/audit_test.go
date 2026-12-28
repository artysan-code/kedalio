package memory

import (
	"fmt"
	"reflect"
	"testing"
)

func TestHasOpening(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want bool
	}{
		"sentence":         {"# T\n\nThis page says what it is.\n\nMore.", true},
		"front matter":     {"---\nkind: concept\n---\n# T\n\nThis page says what it is.", true},
		"no title":         {"This page says what it is.", true},
		"straight to list": {"# T\n\n- one\n- two", false},
		"heading first":    {"# T\n\n## Part\n\nText here and more.", false},
		"table":            {"# T\n\n| a | b |\n|---|---|", false},
		"quote":            {"# T\n\n> said somebody", false},
		"title only":       {"# T\n", false},
		"empty":            {"", false},
	} {
		if got := HasOpening(c.body); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestOwnerAuthor(t *testing.T) {
	for by, want := range map[string]bool{"owner": true, "oauth:laptop": true, "oauth:agent [cloud]": true, "oauth:agent [cloud inbox]": false, "oauth:agent [cloud read]": false,
		"oauth:agent [read]": false, "oauth:agent [inbox]": false, "token:x [cloud]": false, "upkeep": false, "token:ci": false} {
		if got := OwnerAuthor(by, "owner"); got != want {
			t.Errorf("%s: %v", by, got)
		}
	}
}

func TestRenameCandidateNeedsOneNearNameAndASomewhatLongOne(t *testing.T) {
	paths := []string{"notes/espresso-grinder.md", "notes/kettle.md", "projects/ab.md"}
	if got := renameCandidate("espresso-grindr", paths); got != "notes/espresso-grinder.md" {
		t.Errorf("typo: %q", got)
	}
	if got := renameCandidate("ac", paths); got != "" {
		t.Errorf("short: %q", got)
	}
	if got := renameCandidate("nothing-like-it", paths); got != "" {
		t.Errorf("far: %q", got)
	}
	if got := renameCandidate("kettel", append(paths, "notes/kettle2.md")); got != "" {
		t.Errorf("two near: %q", got)
	}
}

func TestAuditOnAMadeUpMemory(t *testing.T) {
	c, s := newCollections(t)
	s.Areas = AreasEN
	for _, w := range []struct{ path, by, body string }{
		{"notes/hub.md", "owner", "# Hub\n\nThe hub of the notes, see [[notes/linked]] and [[notes/lnked]] and [[notes/gone-page]]."},
		{"notes/linked.md", "owner", "# Linked\n\nA page that the hub points at. It cites the Grinder Manual."},
		{"notes/alone.md", "owner", "# Alone\n\n- starts with a list\n"},
		{"notes/agent.md", "oauth:agent [inbox]", "# Agent\n\nWritten by a narrowed client, to be read."},
		{"diary/2026-01.md", "upkeep", "# Diary\n\n- 09:00 something"},
		{"me/me.md", "owner", "# Me\n\nThe entry point of the memory."},
	} {
		if _, err := s.Write(ctx, w.path, w.body, w.by); err != nil {
			t.Fatal(err)
		}
	}
	// two collections: one empty, one with a document a page cites and one nobody does
	if _, err := c.Save(ctx, "owner", CollectionInput{Name: "Empty Shelf"}, ""); err != nil {
		t.Fatal(err)
	}
	col, err := c.Save(ctx, "owner", CollectionInput{Name: "Stack Docs"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"Grinder Manual", "Kettle Warranty"} {
		if _, err := c.AddDocument(ctx, "owner", col.ID, mdFile(d+".md", "# "+d+"\n\nText of the document.")); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Audit(ctx, AuditOpts{Owner: "owner", MaxWords: func(string) int { return 8 }, Cap: 2, Index: c.Index})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Finding{}
	var names []string
	for _, f := range got {
		by[f.Name] = f
		names = append(names, f.Name)
	}
	if !reflect.DeepEqual(names, Audits) {
		t.Fatalf("names %v", names)
	}
	check := func(name string, count int, paths ...string) {
		t.Helper()
		f := by[name]
		if f.Count != count || !reflect.DeepEqual(f.Paths, append([]string{}, paths...)) {
			t.Errorf("%s: %+v, want %d %v", name, f, count, paths)
		}
	}
	check("broken_links", 2, "notes/hub.md: notes/gone-page", "notes/hub.md: notes/lnked")
	check("rename_candidates", 1, "notes/hub.md: notes/lnked -> notes/linked.md")
	check("no_opening", 1, "notes/alone.md")
	check("not_by_owner", 1, "notes/agent.md")
	check("empty_collections", 1, "Empty Shelf")
	check("uncited_documents", 1, "Stack Docs / Kettle Warranty.md")
	if !by["orphans"].More || by["orphans"].Count < 3 || len(by["orphans"].Paths) != 2 {
		t.Errorf("orphans capped: %+v", by["orphans"])
	}
}

func TestFileExtStripsOnlyKnownFileExtensions(t *testing.T) {
	for title, want := range map[string]string{"setup.md": ".md", "Manual.PDF": ".PDF", "Report v2.0": "", "Notes": "", "v1.2.3": "", "a.docx": ".docx"} {
		if got := fileExt(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

func TestLightAuditLeavesOutTheAuditsThatReadText(t *testing.T) {
	s, _ := memStore(t)
	s.Areas = AreasEN
	if _, err := s.Write(ctx, "notes/list.md", "# List\n\n- starts with a list\n", "agent"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Audit(ctx, AuditOpts{Owner: "owner", Light: true})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got {
		names = append(names, f.Name)
		if f.Name == "not_by_owner" && f.Count != 1 {
			t.Errorf("not_by_owner %+v", f)
		}
	}
	if want := []string{"orphans", "broken_links", "not_by_owner", "empty_collections", "rename_candidates"}; !reflect.DeepEqual(names, want) {
		t.Errorf("light audits %v, want %v", names, want)
	}
}

func TestUncitedDocumentsCountsATaskThatNamesTheDocumentAndKeepsATitleWithADot(t *testing.T) {
	c, s := newCollections(t)
	s.Areas = AreasEN
	col, err := c.Save(ctx, "owner", CollectionInput{Name: "Stack Docs"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Grinder Manual.md", "Report v2.0.txt", "Kettle Warranty.md"} {
		if _, err := c.AddDocument(ctx, "owner", col.ID, mdFile(name, "# "+name+"\n\nText.")); err != nil {
			t.Fatal(err)
		}
	}
	// the task names the first; a page names the second by its whole title, dot included
	if _, err := s.Write(ctx, "tasks/t-20261201-abc123.md", "# Read\n\nRead the grinder manual first.", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(ctx, "notes/report.md", "# Report\n\nSee the report v2.0 for numbers.", "owner"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Audit(ctx, AuditOpts{Owner: "owner", Index: c.Index})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		if f.Name == "uncited_documents" && !reflect.DeepEqual(f.Paths, []string{"Stack Docs / Kettle Warranty.md"}) {
			t.Errorf("uncited %+v", f)
		}
	}
}

func TestStatsListsTheBiggestAreasAndCountsTheRest(t *testing.T) {
	s, _ := memStore(t)
	for i := range StatsAreas + 3 {
		if _, err := s.Write(ctx, fmt.Sprintf("area%02d/page.md", i), "# P\n\nA page.", "owner"); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.Stats(ctx, nil, StatsLimits{})
	if err != nil || len(st.Areas) != StatsAreas || st.AreasMore != 3 {
		t.Fatalf("areas %d more %d %v", len(st.Areas), st.AreasMore, err)
	}
}

// The areas of a database made in Italian (diario, inbox, io) are the logs and entry points: no opening is asked of
// the diary, no broken link of it, and `io` is not an orphan.
func TestStatsAndAuditOnAnItalianDatabase(t *testing.T) {
	s, _ := memStore(t)
	if s.Areas != AreasIT {
		t.Fatal("memStore is not Italian")
	}
	for path, body := range map[string]string{
		"diario/2026-01.md": "# Diario\n\n- 09:00 visto [[note/sparita]]",
		"io/io.md":          "# Io\n\nLa pagina di ingresso.",
		"note/sola.md":      "# Sola\n\n- elenco subito\n",
	} {
		if _, err := s.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.Stats(ctx, nil, StatsLimits{})
	if err != nil || st.Pages != 3 || len(st.Areas) != 3 {
		t.Fatalf("stats %+v %v", st, err)
	}
	got, err := s.Audit(ctx, AuditOpts{Owner: "owner", MaxWords: func(string) int { return 800 }})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Finding{}
	for _, f := range got {
		by[f.Name] = f
	}
	if !reflect.DeepEqual(by["orphans"].Paths, []string{"note/sola.md"}) || by["broken_links"].Count != 0 ||
		!reflect.DeepEqual(by["no_opening"].Paths, []string{"note/sola.md"}) {
		t.Errorf("findings %+v", by)
	}
}
