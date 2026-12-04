package memory

import (
	"context"
	"testing"
)

func TestLivePagesIsKeptUntilAWriteMovesOrRemovesAPage(t *testing.T) {
	s, _ := brain(t)
	ctx := context.Background()
	has := func(path, title string) bool {
		t.Helper()
		all, err := s.LivePages(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			if p.Path == path && (title == "" || p.Title == title) {
				return true
			}
		}
		return false
	}
	if has("note/nuova.md", "") {
		t.Fatal("the page exists before it is written")
	}
	write(t, s, "note/nuova.md", pageOf("Nuova", "Un testo."))
	if !has("note/nuova.md", "Nuova") {
		t.Fatal("a cached list does not know a page written after it")
	}
	write(t, s, "note/nuova.md", pageOf("Rinominata", "Un testo."))
	if has("note/nuova.md", "Nuova") || !has("note/nuova.md", "Rinominata") {
		t.Error("a cached list keeps the old title of a rewritten page")
	}
	if err := s.Remove(ctx, "note/nuova.md", "test"); err != nil {
		t.Fatal(err)
	}
	if has("note/nuova.md", "") {
		t.Error("a removed page is still in the cached list")
	}
	a, _ := s.LivePages(ctx)
	b, _ := s.LivePages(ctx)
	if len(a) > 0 && &a[0] != &b[0] {
		t.Error("nothing was written: the list is read again")
	}
}
