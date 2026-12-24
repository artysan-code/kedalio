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

// move does what memory_write op move does: the new page, the old one removed, and the move recorded when record.
func (r *authorRig) move(from, to, by string, days int, record bool) {
	r.t.Helper()
	d, err := r.Get(ctx, from)
	if err != nil || d == nil {
		r.t.Fatal(err, d)
	}
	r.day = r.day.AddDate(0, 0, days)
	w, err := r.Write(ctx, to, d.Body, by)
	if err != nil {
		r.t.Fatal(err)
	}
	r.day = r.day.Add(time.Millisecond)
	if err := r.Remove(ctx, from, by); err != nil {
		r.t.Fatal(err)
	}
	if record {
		if err := r.RecordMove(ctx, to, w.Rev, from, d.Rev); err != nil {
			r.t.Fatal(err)
		}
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

// show is each line as «text|by|day|rev», «unknown» in place of by (and rev 0) when it is.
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
	wantShow(t, r.authors("a/p.md"), "third|owner|2026-01-01|1", "* first (inferred)|owner|2026-01-01|1", "-   second  x|bot|2026-01-02|2")
}

func TestLineAuthorsDuplicateRulesAndBullets(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "# T\n\n---\n\n- item\n- item\n\n---\n", "owner", 0)
	r.write("a/p.md", "# T\n\n---\n\n- item\n- item\n\n---\n\n- item\n", "bot", 1)
	wantShow(t, r.authors("a/p.md"), "# T|owner|2026-01-01|1", "---|owner|2026-01-01|1", "- item|owner|2026-01-01|1",
		"- item|owner|2026-01-01|1", "---|owner|2026-01-01|1", "- item|bot|2026-01-02|2")
}

func TestLineAuthorsLargeChangeFallsBack(t *testing.T) {
	r := newAuthorRig(t)
	n := 2100 // n*n cells are past lcsCells
	var a, b []string
	for i := range n {
		a = append(a, fmt.Sprintf("a%d", i))
		b = append(b, fmt.Sprintf("b%d", i))
	}
	r.write("a/p.md", strings.Join(append(a, "keep"), "\n"), "owner", 0)
	r.write("a/p.md", strings.Join(append([]string{"keep"}, b...), "\n"), "bot", 1)
	got := r.authors("a/p.md")
	if len(got.Lines) != n+1 || got.Lines[0].Text != "keep" || got.Lines[0].By != "owner" || got.Lines[1].By != "bot" {
		t.Errorf("%d lines, first %+v", len(got.Lines), got.Lines[0])
	}
}

func TestLineAuthorsMovedPage(t *testing.T) {
	r := newAuthorRig(t)
	r.write("old/p.md", "one\ntwo\n", "owner", 0)
	r.write("old/p.md", "one\ntwo\nthree\n", "bot", 1)
	r.move("old/p.md", "new/p.md", "mover", 1, true)
	r.write("new/p.md", "one\ntwo\nthree\nfour\n", "owner", 1)
	a := r.authors("new/p.md")
	wantShow(t, a,
		"one|owner|2026-01-01|1|old/p.md",
		"two|owner|2026-01-01|1|old/p.md",
		"three|bot|2026-01-02|2|old/p.md",
		"four|owner|2026-01-04|2")
	if a.MovedFrom != "old/p.md" || a.UnrecordedMove || a.More {
		t.Errorf("%+v", a)
	}
}

func TestLineAuthorsMoveChain(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\n", "alice", 0)
	r.move("a/p.md", "b/p.md", "mover", 1, true)
	r.write("b/p.md", "one\ntwo\n", "bob", 1)
	r.move("b/p.md", "c/p.md", "mover", 1, true)
	r.write("c/p.md", "one\ntwo\nthree\n", "carol", 1)
	wantShow(t, r.authors("c/p.md"),
		"one|alice|2026-01-01|1|a/p.md", "two|bob|2026-01-03|2|b/p.md", "three|carol|2026-01-05|2")
}

func TestLineAuthorsUnrecordedMoveIsUnknown(t *testing.T) {
	r := newAuthorRig(t)
	r.write("old/p.md", "one\ntwo\n", "alice", 0)
	r.move("old/p.md", "new/p.md", "mover", 1, false)
	r.write("new/p.md", "one\ntwo\nthree\n", "bob", 1)
	a := r.authors("new/p.md")
	// never the mover's name
	wantShow(t, a, "one|unknown|2026-01-02|0", "two|unknown|2026-01-02|0", "three|bob|2026-01-03|2")
	if !a.UnrecordedMove || a.MovedFrom != "" {
		t.Errorf("%+v", a)
	}
	// a page that is only new is not doubted
	r.write("x/n.md", "fresh\n", "alice", 1)
	if a := r.authors("x/n.md"); a.UnrecordedMove || a.Lines[0].Unknown {
		t.Errorf("a new page: %+v", a)
	}
}

func TestLineAuthorsMoveAtTheEdgeOfTheWindow(t *testing.T) {
	for _, after := range []int{AuthorsMaxRevisions - 1, AuthorsMaxRevisions - 5} {
		r := newAuthorRig(t)
		r.write("old/p.md", "keep\n", "alice", 0)
		r.move("old/p.md", "new/p.md", "mover", 1, true)
		for i := range after {
			r.write("new/p.md", fmt.Sprintf("keep\nline %d\n", i), "owner", 0)
		}
		a := r.authors("new/p.md")
		if a.Compared > AuthorsMaxRevisions {
			t.Errorf("after %d: compared %d", after, a.Compared)
		}
		l := a.Lines[0]
		switch {
		case after == AuthorsMaxRevisions-1 && !(a.More && l.Unknown):
			// the move is the 200th revision back: older history is said to exist, never the mover's name
			t.Errorf("exactly 200: more %v, line %+v", a.More, l)
		case after < AuthorsMaxRevisions-1 && (l.By != "alice" || l.Path != "old/p.md"):
			t.Errorf("room to follow: %+v", l)
		}
	}
}

func TestLineAuthorsRedactedFormIsUnknown(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\ntoken: abc\n", "bot", 0)
	r.write("a/p.md", "one\ntoken: abc\nthree\n", "owner", 1)
	if _, err := r.db.ExecContext(ctx, "update revisions set body = replace(body, 'abc', ?) where path = 'a/p.md' and rev = 1", HiddenMark+" x›"); err != nil {
		t.Fatal(err)
	}
	// «token: abc» differs from the redacted rev 1 only by the redaction: not the next author's
	wantShow(t, r.authors("a/p.md"), "one|bot|2026-01-01|1", "token: abc|unknown|2026-01-02|0", "three|owner|2026-01-02|2")
}

func TestLineAuthorsMissingRevisionIsUnknown(t *testing.T) {
	r := newAuthorRig(t)
	r.write("a/p.md", "one\n", "owner", 0)
	r.write("a/p.md", "one\ntwo\n", "bot", 1)
	r.write("a/p.md", "one\ntwo\nthree\n", "owner", 1)
	if _, err := r.db.ExecContext(ctx, "delete from revisions where path = 'a/p.md' and rev = 2"); err != nil {
		t.Fatal(err)
	}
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
	wantShow(t, r.authors("a/p.md"), "one|owner|2026-01-01|1") // put back, not written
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
