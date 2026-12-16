package memory

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// authorRig is a store whose clock the test sets: each write is by an author on a day.
type authorRig struct {
	*Store
	t   *testing.T
	day time.Time
}

func newAuthorRig(t *testing.T) *authorRig {
	st, _ := memStore(t)
	r := &authorRig{Store: st, t: t, day: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	st.now = func() time.Time { return r.day }
	return r
}

func (r *authorRig) write(path, body, by string, days int) {
	r.t.Helper()
	r.day = r.day.AddDate(0, 0, days)
	if _, err := r.Write(ctx, path, body, by); err != nil {
		r.t.Fatal(err)
	}
}

// move does what memory_write op move does: the new page, then the old one removed.
func (r *authorRig) move(from, to, by string, days int) {
	r.t.Helper()
	d, err := r.Get(ctx, from)
	if err != nil || d == nil {
		r.t.Fatal(err, d)
	}
	r.day = r.day.AddDate(0, 0, days)
	if _, err := r.Write(ctx, to, d.Body, by); err != nil {
		r.t.Fatal(err)
	}
	r.day = r.day.Add(time.Millisecond)
	if err := r.Remove(ctx, from, by); err != nil {
		r.t.Fatal(err)
	}
}

func (r *authorRig) authors(path string) *LineAuthorsResult {
	r.t.Helper()
	a, err := r.LineAuthors(ctx, path)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

// show is each line as «text|by|day|rev», «unknown» in place of by when it is.
func show(a *LineAuthorsResult) string {
	var out []string
	for _, l := range a.Lines {
		by := l.By
		if l.Unknown {
			by = "unknown"
		}
		s := fmt.Sprintf("%s|%s|%s|%d", l.Text, by, l.Day, l.Rev)
		if l.Path != "" {
			s += "|" + l.Path
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func wantShow(t *testing.T, a *LineAuthorsResult, want ...string) {
	t.Helper()
	if got := show(a); got != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func TestLineAuthorsSeveralAuthors(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\ntwo\n", "owner", 0)
	r.write("a/p.md", "one\ntwo\nthree\n", "oauth:claude", 1)
	r.write("a/p.md", "one\ntwo edited\nthree\n", "owner", 1)
	wantShow(t, r.authors("a/p.md"),
		"one|owner|2026-01-01|1",
		"two edited|owner|2026-01-03|3",
		"three|oauth:claude|2026-01-02|2")
}

func TestLineAuthorsEditedThenRestored(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "keep\nalpha\n", "owner", 0)
	r.write("a/p.md", "keep\nbeta\n", "bot", 1)
	r.write("a/p.md", "keep\nalpha\n", "owner", 1)
	// «alpha» is in its present form from the third revision: the owner put it back
	wantShow(t, r.authors("a/p.md"), "keep|owner|2026-01-01|1", "alpha|owner|2026-01-03|3")
}

func TestLineAuthorsMovedLineAndMarks(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "- first\n- second\n- third\n", "owner", 0)
	// reordered, a list mark changed, spaces changed, «(inferred)» added: none of it is new
	r.write("a/p.md", "third\n* first (inferred)\n-   second  x\n", "bot", 1)
	r.write("a/p.md", "third\n* first (inferred)\n-   second  x\n", "bot", 1)
	a := r.authors("a/p.md")
	wantShow(t, a, "third|owner|2026-01-01|1", "* first (inferred)|owner|2026-01-01|1", "-   second  x|bot|2026-01-02|2")
}

func TestLineAuthorsMovedPage(t *testing.T) {
	r := newAuthorRig(t)
	r.write("old/p.md", "one\ntwo\n", "owner", 0)
	r.write("old/p.md", "one\ntwo\nthree\n", "bot", 1)
	r.move("old/p.md", "new/p.md", "owner", 1)
	r.write("new/p.md", "one\ntwo\nthree\nfour\n", "owner", 1)
	a := r.authors("new/p.md")
	wantShow(t, a,
		"one|owner|2026-01-01|1|old/p.md",
		"two|owner|2026-01-01|1|old/p.md",
		"three|bot|2026-01-02|2|old/p.md",
		"four|owner|2026-01-04|2")
	if a.MovedFrom != "old/p.md" || a.StartsAtMove {
		t.Errorf("moved from %q, starts at move %v", a.MovedFrom, a.StartsAtMove)
	}
}

func TestLineAuthorsMovedPageNotRecognised(t *testing.T) {
	r := newAuthorRig(t)
	// two removed pages with the same text at once: not certain which one it came from
	r.write("x/a.md", "same\n", "owner", 0)
	r.write("x/b.md", "same\n", "bot", 0)
	r.day = r.day.AddDate(0, 0, 1)
	if _, err := r.Write(ctx, "y/c.md", "same\n", "owner"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"x/a.md", "x/b.md"} {
		if err := r.Remove(ctx, p, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	a := r.authors("y/c.md")
	wantShow(t, a, "same|owner|2026-01-02|1")
	if a.MovedFrom != "" || !a.StartsAtMove {
		t.Errorf("moved from %q, starts at move %v", a.MovedFrom, a.StartsAtMove)
	}
}

func TestLineAuthorsRedactedRevision(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\n", "owner", 0)
	r.write("a/p.md", "one\ntwo\n", "bot", 1)
	r.write("a/p.md", "one\ntwo\nthree\n", "owner", 1)
	if _, err := r.db.ExecContext(ctx, "update revisions set body = '' where path = 'a/p.md' and rev = 2"); err != nil {
		t.Fatal(err)
	}
	// what the next revision shows beyond «one» may have come in the revision whose text is gone: unknown, never a guess
	wantShow(t, r.authors("a/p.md"), "one|owner|2026-01-01|1", "two|unknown|2026-01-03|0", "three|unknown|2026-01-03|0")
}

func TestLineAuthorsDeletedAndRestored(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\n", "owner", 0)
	if err := r.Remove(ctx, "a/p.md", "owner"); err != nil {
		t.Fatal(err)
	}
	r.day = r.day.AddDate(0, 0, 2)
	if _, err := r.Restore(ctx, "a/p.md", 1, "bot"); err != nil {
		t.Fatal(err)
	}
	wantShow(t, r.authors("a/p.md"), "one|bot|2026-01-03|3")
}

func TestLineAuthorsUpkeepSplit(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/hub.md", "# Hub\n\n## One\nfirst\n\n## Two\nsecond\n", "owner", 0)
	r.write("a/two.md", "## Two\nsecond\n", "upkeep", 1)
	r.write("a/hub.md", "# Hub\n\n## One\nfirst\n\n[[two]]\n", "upkeep", 0)
	wantShow(t, r.authors("a/two.md"), "## Two|upkeep|2026-01-02|1", "second|upkeep|2026-01-02|1")
	wantShow(t, r.authors("a/hub.md"), "# Hub|owner|2026-01-01|1", "## One|owner|2026-01-01|1",
		"first|owner|2026-01-01|1", "[[two]]|upkeep|2026-01-02|2")
}

func TestLineAuthorsCRLFAndEmpty(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\r\ntwo\r\n", "owner", 0)
	r.write("a/p.md", "one\ntwo\nthree\n", "bot", 1)
	wantShow(t, r.authors("a/p.md"), "one|owner|2026-01-01|1", "two|owner|2026-01-01|1", "three|bot|2026-01-02|2")
	r.write("a/e.md", "\n\n  \n", "owner", 0)
	if a := r.authors("a/e.md"); len(a.Lines) != 0 {
		t.Errorf("empty page has lines: %s", show(a))
	}
}

func TestLineAuthorsMoreThanTheLimit(t *testing.T) {
	r := newAuthorRig(t)
	for i := range AuthorsMaxRevisions + 5 {
		r.write("a/p.md", fmt.Sprintf("old\nline %d\n", i), "owner", 1)
	}
	a := r.authors("a/p.md")
	if !a.More || a.Compared != AuthorsMaxRevisions {
		t.Fatalf("more %v compared %d", a.More, a.Compared)
	}
	if !a.Lines[0].Unknown || a.Lines[1].Unknown {
		t.Errorf("an old line is unknown, the last one is not: %s", show(a))
	}
}

// the time on the page the brief names: 200 revisions of 600 words
func TestLineAuthorsTime(t *testing.T) {
	r := newAuthorRig(t)
	var lines []string
	for i := range 60 {
		lines = append(lines, strings.TrimSpace(strings.Repeat(fmt.Sprintf("word%d ", i), 10)))
	}
	for i := range AuthorsMaxRevisions {
		lines[i%60] += " x"
		r.write("a/p.md", strings.Join(lines, "\n"), "owner", 0)
	}
	start := time.Now()
	a := r.authors("a/p.md")
	t.Logf("200 revisions of 600 words: %v, %d lines", time.Since(start), len(a.Lines))
	if len(a.Lines) != 60 {
		t.Errorf("%d lines", len(a.Lines))
	}
}
