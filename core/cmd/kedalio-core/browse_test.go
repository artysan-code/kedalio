package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"kedalio/core/memory"
)

// browseFixture is a data folder with three pages: a hub that links to two notes (one of them with an aka) and to a page that does not exist.
func browseFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, s, _, err := openMemory(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for path, body := range map[string]string{
		"notes/hub.md":    "# Hub\n\nThe hub names [[notes/first]] and [[notes/second]] and a [[notes/gone]].\n",
		"notes/first.md":  "---\naka: Garden\n---\n# First note\n\nTomatoes grow in the garden.\n",
		"notes/second.md": "# Second note\n\nBack to [[notes/hub]].\n",
	} {
		if _, err := s.Write(context.Background(), path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func browseRun(t *testing.T, dir, script string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	args := []string{"-data", dir, "-width", "60", "-height", "200", "-no-color"}
	if err := runBrowse(context.Background(), args, strings.NewReader(script), &out, &errOut); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

func TestBrowseSessionOnARealDatabase(t *testing.T) {
	dir := browseFixture(t)
	out := browseRun(t, dir, strings.Join([]string{
		"/tomatoes", // search: first note
		"1",         // open it
		"b",         // backlinks: the hub reaches it by its aka
		"..",        // back to the page
		"..",        // back to the results
		"ls notes/h",
		"1", // open the hub
		"o", // forward links
		"s", // stats
		"a", // audits
		"q",
		"s", // never read: q ended the session
	}, "\n")+"\n")
	for _, want := range []string{
		"recent pages:", "notes/first.md", // home
		"First note (notes/first.md)", "Tomatoes grow", // the page
		"notes/hub.md",                                // backlink
		"Hub (notes/hub.md)",                          // opened from ls
		"notes/second.md",                             // a forward link
		"pages,", "words", "areas:", "longest pages:", // stats
		"broken_links: 1", "notes/hub.md: notes/gone", // audit
	} {
		if !strings.Contains(out, want) {
			t.Errorf("session lacks %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "longest pages:") != 1 {
		t.Errorf("a command after q ran:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("escape codes with -no-color and no terminal:\n%s", out)
	}
}

func TestBrowseEndsAtEndOfInputAndWritesNothing(t *testing.T) {
	dir := browseFixture(t)
	d, s, _, err := openMemory(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := s.List(context.Background(), "", memory.ListOpts{Limit: 1000})
	d.Close()

	out := browseRun(t, dir, "/garden\n")
	if !strings.HasSuffix(out, "> \n") {
		t.Errorf("no prompt at the end of input: %q", out)
	}
	d, s, _, err = openMemory(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	after, _ := s.List(context.Background(), "", memory.ListOpts{Limit: 1000})
	if len(before) != len(after) {
		t.Errorf("browse changed the page count: %d -> %d", len(before), len(after))
	}
	for i := range before {
		if before[i].Rev != after[i].Rev {
			t.Errorf("%s changed revision", before[i].Path)
		}
	}
}

func TestBrowseRejectsAStrayArgument(t *testing.T) {
	err := runBrowse(context.Background(), []string{"extra"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "usage: kedalio-core browse") {
		t.Errorf("err = %v", err)
	}
}

func TestStoreSourceMapsFields(t *testing.T) {
	dir := browseFixture(t)
	d, s, ix, err := openMemory(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	src := storeSource{ctx: context.Background(), s: s, ix: ix}

	p, err := src.Page("notes/first.md")
	if err != nil || p.Title != "First note" || !strings.Contains(p.Body, "Tomatoes") {
		t.Errorf("page = %+v, %v", p, err)
	}
	if _, err := src.Page("notes/none.md"); err == nil {
		t.Error("a missing page is an error, not an empty page")
	}
	if _, err := src.Page("doc:abc"); err != errBrowseDocument {
		t.Errorf("a document: %v", err)
	}

	items, err := src.List("notes/", 10)
	if err != nil || len(items) != 3 {
		t.Fatalf("list = %+v, %v", items, err)
	}
	hits, err := src.Search("tomatoes", 5)
	if err != nil || len(hits) != 1 || hits[0].Path != "notes/first.md" || hits[0].Title != "First note" {
		t.Errorf("search = %+v, %v", hits, err)
	}

	l, err := src.Links("notes/hub.md")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range l.Out {
		got[o.Target] = o.Path
	}
	if got["notes/first"] != "notes/first.md" || got["notes/second"] != "notes/second.md" || got["notes/gone"] != "" {
		t.Errorf("out = %+v", l.Out)
	}
	l, err = src.Links("notes/first.md")
	if err != nil || len(l.Back) != 1 || l.Back[0] != "notes/hub.md" {
		t.Errorf("back = %+v, %v", l, err)
	}

	st, err := src.Stats()
	if err != nil || st.Pages < 3 || st.Words == 0 || st.DatabaseBytes == 0 || len(st.Areas) == 0 || len(st.Largest) == 0 {
		t.Errorf("stats = %+v, %v", st, err)
	}
	fs, err := src.Audit()
	if err != nil || len(fs) != len(memory.Audits) {
		t.Fatalf("audit = %+v, %v", fs, err)
	}
	for _, f := range fs {
		if f.Name == "broken_links" && (f.Count != 1 || len(f.Paths) != 1) {
			t.Errorf("broken_links = %+v", f)
		}
	}
}

func TestTerminalSize(t *testing.T) {
	t.Setenv("COLUMNS", "")
	t.Setenv("LINES", "")
	if w, h := terminalSize(0, 0); w != 80 || h != 24 {
		t.Errorf("default %dx%d", w, h)
	}
	t.Setenv("COLUMNS", "100")
	t.Setenv("LINES", "40")
	if w, h := terminalSize(0, 0); w != 100 || h != 40 {
		t.Errorf("env %dx%d", w, h)
	}
	if w, h := terminalSize(50, 10); w != 50 || h != 10 {
		t.Errorf("flags %dx%d", w, h)
	}
	if isTerminal(&bytes.Buffer{}) {
		t.Error("a buffer is not a terminal")
	}
}
