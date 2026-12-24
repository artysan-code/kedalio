package memory

import (
	"regexp"
	"strings"
	"testing"

	"kedalio/core/memory/search"
)

func TestForgetRewritesVersionsAndDocumentsInPlace(t *testing.T) {
	s, ix := recallStore(t)
	writeAll(t, s, "people/bob.md", "# Bob Zanzibar\n\ncall 555 0142\n", "# Bob Zanzibar\n\ncall him\n")
	col, err := ix.CreateCollection(ctx, "manuals", search.CollectionFields{})
	if err != nil {
		t.Fatal(err)
	}
	pdf := []byte("%PDF-1.4 (555 0142)")
	// two documents whose origins become the same once the number is gone, and a file that cannot be rewritten
	for _, origin := range []string{"a 555 0142", "a [removed]"} {
		if _, err := ix.AddDocument(ctx, search.NewDocument{Collection: col, Kind: search.KindPDF, Title: "Manual", Origin: origin,
			Sections: []search.Section{{Text: "ring 555 0142"}},
			Original: &search.Original{OriginalInfo: search.OriginalInfo{Name: "m.pdf", Type: "application/pdf"}, Bytes: pdf}}); err != nil {
			t.Fatal(err)
		}
	}
	re := regexp.MustCompile(regexp.QuoteMeta("555 0142"))

	dry, err := s.Forget(ctx, re, true)
	if err != nil || dry.Found[forgetOldPages] != (Count{1, 1}) || dry.Found[forgetDocuments].Places != 2 || dry.Files != 2 {
		t.Fatalf("dry: %+v %v", dry, err)
	}
	if !strings.Contains(bodyAt(t, s, "people/bob.md", 1), "555 0142") {
		t.Fatal("the dry run wrote")
	}
	if _, err := s.Forget(ctx, re, false); err != nil {
		t.Fatal(err)
	}
	if got := bodyAt(t, s, "people/bob.md", 1); !strings.HasSuffix(got, "# Bob Zanzibar\n\ncall [removed]\n") {
		t.Errorf("@1 is %q", got)
	}
	docs, err := ix.Documents(ctx, col, false)
	if err != nil || len(docs) != 2 || docs[0].Origin == docs[1].Origin {
		t.Fatalf("documents: %+v %v", docs, err)
	}
	var kept []byte
	if err := s.db.QueryRowContext(ctx, "select bytes from search_document_originals limit 1").Scan(&kept); err != nil || string(kept) != string(pdf) {
		t.Errorf("a file that is not text was rewritten: %q %v", kept, err)
	}
}
