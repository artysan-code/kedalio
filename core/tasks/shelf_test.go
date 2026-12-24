package tasks

import (
	"database/sql"
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/memory"
)

// twoBooks are two books over one file, each with its own connections: two processes of the owner's (two clients over
// stdio) as SQLite sees them.
func twoBooks(t *testing.T) (*Book, *Book) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "core.db")
	open := func() *Book {
		d, err := db.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if err := memory.Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		if err := Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		s := memory.New(d, nil)
		t.Cleanup(func() { s.Close() })
		return NewBook(s, d, "alice", time.UTC, "test")
	}
	return open(), open()
}

// asWritten is the tasks parsed from every page, with nothing kept: what List must say.
func asWritten(t *testing.T, b *Book) []Task {
	t.Helper()
	out := []Task{}
	for _, r := range must(b.taskRows(ctx)) {
		if x := FromFile(r.Body, b.Me); x != nil {
			out = append(out, *x)
		}
	}
	return out
}

func sameAsPages(t *testing.T, b *Book, after string) {
	t.Helper()
	if got, want := must(b.List(ctx)), asWritten(t, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("after %s the list is not what the pages say: %d tasks, %d on the pages", after, len(got), len(want))
	}
}

func TestListParsesOnlyThePagesWrittenSince(t *testing.T) {
	b, _ := twoBooks(t)
	for i := range 30 {
		mustAdd(t, b, Input{Title: fmt.Sprintf("task %d", i)})
	}
	must(b.List(ctx))
	parsed := b.shelf.parsed
	one := mustAdd(t, b, Input{Title: "one more"})
	if got := must(b.List(ctx)); len(got) != 31 {
		t.Fatalf("%d tasks, want 31", len(got))
	}
	if n := b.shelf.parsed - parsed; n != 1 {
		t.Errorf("one task written, %d pages parsed", n)
	}
	// a commit that changes no page (the activity log makes one after every call) costs nothing
	if _, err := b.DB.Exec("create table other (x); insert into other values (1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Store.Write(ctx, "notes/plain.md", page("Plain"), "test"); err != nil {
		t.Fatal(err)
	}
	parsed = b.shelf.parsed
	must(b.List(ctx))
	if n := b.shelf.parsed - parsed; n != 0 {
		t.Errorf("no task changed, %d pages parsed", n)
	}
	must(b.Update(ctx, one.ID, Input{Status: Done}, ""))
	sameAsPages(t, b, "a close")
}

// Whatever changes a page, in this process or in another, the list says what the pages say.
func TestListFollowsEveryKindOfChange(t *testing.T) {
	a, b := twoBooks(t)
	x := mustAdd(t, a, Input{Title: "first", Labels: &[]string{"red"}})
	y := mustAdd(t, a, Input{Title: "second", Notes: S("the key is sk-abc")})
	pathOf := func(t Task) string { return "tasks/" + t.ID + ".md" }
	steps := []struct {
		name string
		do   func() error
	}{
		{"an update", func() error { _, err := a.Update(ctx, x.ID, Input{Title: "first, renamed"}, ""); return err }},
		{"a removal", func() error { return a.Store.Remove(ctx, pathOf(x), "test") }},
		{"a restore", func() error { _, err := a.Store.Restore(ctx, pathOf(x), 1, "test"); return err }},
		{"a stamp", func() error { return a.Store.SetStamps(ctx, pathOf(x), "2025-01-02T03:04:05Z", "", "") }},
		{"a redaction, which adds no revision", func() error {
			return inTx(a.DB, func(tx *sql.Tx) error {
				if _, err := tx.Exec("update docs set body = replace(body, 'sk-abc', '***') where path = ?", pathOf(y)); err != nil {
					return err
				}
				_, err := tx.Exec("update asof_epoch set n = n + 1 where id = 1")
				return err
			})
		}},
		{"revisions taken out", func() error {
			return inTx(a.DB, func(tx *sql.Tx) error {
				if _, err := tx.Exec("delete from revisions where path = ? and rev = 1", pathOf(y)); err != nil {
					return err
				}
				_, err := tx.Exec("update asof_epoch set n = n + 1 where id = 1")
				return err
			})
		}},
		{"a page that is no task any more", func() error { _, err := a.Store.Write(ctx, pathOf(y), "no front matter", "test"); return err }},
	}
	sameAsPages(t, b, "the first reading")
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		sameAsPages(t, a, s.name+" of its own")
		sameAsPages(t, b, s.name+" of another process")
	}
}

func inTx(d *sql.DB, f func(*sql.Tx) error) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// The list is the caller's: one that sorts or cuts it changes nothing for the next.
func TestListIsACopy(t *testing.T) {
	b := newBook(t)
	for i := range 5 {
		mustAdd(t, b, Input{Title: fmt.Sprintf("task %d", i)})
	}
	got := must(b.List(ctx))
	rand.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
	got[0].Title = "changed by the caller"
	sameAsPages(t, b, "a caller that shuffled its list")
}

// Two processes write while both read: nobody ends with an old list. Run with -race.
func TestListUnderConcurrentWriters(t *testing.T) {
	a, b := twoBooks(t)
	var wg sync.WaitGroup
	for k, book := range []*Book{a, b, a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var mine []Task
			for i := range 15 {
				x, err := book.Add(ctx, Input{Title: fmt.Sprintf("w%d n%d", k, i)})
				if err != nil {
					t.Errorf("add: %v", err)
					return
				}
				mine = append(mine, x)
				all, err := book.List(ctx)
				if err != nil {
					t.Errorf("list: %v", err)
					return
				}
				seen := map[string]bool{}
				for _, y := range all {
					seen[y.ID] = true
				}
				for _, m := range mine {
					if !seen[m.ID] {
						t.Errorf("%s was saved and is not in the list", m.Title)
					}
				}
			}
		}()
	}
	wg.Wait()
	sameAsPages(t, a, "the writers")
	sameAsPages(t, b, "the writers")
}
