package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kedalio/core/activity"
	"kedalio/core/db"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/tasks"
)

// phone is made up: what the tests ask to forget.
const phone = "+39 333 000 1234"

const forgetTask = "tasks/t-20261002-abc123.md"

// seedForget puts the number everywhere a text can be.
func seedForget(t *testing.T, d *sql.DB) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(memory.Migrate(ctx, d))
	ix, err := search.New(ctx, d)
	must(err)
	must(tasks.Migrate(ctx, d))
	must(activity.Migrate(ctx, d))
	s := memory.New(d, ix)
	s.SetTaskIndexer(tasks.Index{Me: "owner"})
	write := func(path string, bodies ...string) {
		t.Helper()
		for _, b := range bodies {
			_, err := s.Write(ctx, path, b, "alice")
			must(err)
		}
	}
	write("people/bob.md", "---\naka: [Bobby, "+phone+"]\n---\n# Bob "+phone+"\n\nplumber zanzibar, see [["+phone+"]]\n")
	write("notes/old.md", "# Old\n\nmarmalade "+phone+" 1\n", "# Old\n\nmarmalade "+phone+" 2\n",
		"# Old\n\nmarmalade "+phone+" 3\n", "# Old\n\nmarmalade only\n")
	write("notes/gone.md", "# Gone\n\n"+phone+"\n")
	must(s.Remove(ctx, "notes/gone.md", "alice"))
	front := "---\nid: t-20261002-abc123\nstatus: todo\ntitle: "
	write(forgetTask, front+"Call "+phone+"\n---\n# Call\n", front+"Call "+phone+" today\n---\n# Call\n\n## Log\n- rang "+phone+"\n")
	write("inbox/2026-12-24-note.md", "# Note\n\n"+phone+"\n")
	col, err := ix.CreateCollection(ctx, "manuals", search.CollectionFields{})
	must(err)
	_, err = ix.AddDocument(ctx, search.NewDocument{Collection: col, Kind: search.KindText, Title: "Boiler " + phone,
		Origin: "boiler.txt", Sections: []search.Section{{Text: "ring " + phone + " for the boiler"}},
		Original: &search.Original{OriginalInfo: search.OriginalInfo{Name: "boiler.txt", Type: "text/plain"},
			Bytes: []byte("ring " + phone + " for the boiler")}})
	must(err)
	_, err = d.ExecContext(ctx, `insert into activity (at, by, tool, op, paths, outcome, ms, question)
		values (1, 'alice', 'memory_recall', 'read', '[]', 'nothing', 1, ?)`, "whose is "+phone+"?")
	must(err)
}

// found is every column of every table that holds text, whatever its type.
func found(t *testing.T, d *sql.DB, text string) []string {
	t.Helper()
	var out []string
	for _, row := range dump(t, d) {
		if strings.Contains(strings.ToLower(row), strings.ToLower(text)) {
			out = append(out, row)
		}
	}
	return out
}

// dump is every value of every table, one line each.
func dump(t *testing.T, d *sql.DB) []string {
	t.Helper()
	list := func(query string) []string {
		rows, err := d.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var out []string
	for _, table := range list("select name from sqlite_master where type = 'table'") {
		for _, col := range list("select name from pragma_table_info('" + table + "')") {
			rows, err := d.Query(fmt.Sprintf(`select "%s" from "%s"`, col, table))
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var v any
				if err := rows.Scan(&v); err != nil {
					t.Fatal(err)
				}
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				out = append(out, fmt.Sprintf("%s.%s: %v", table, col, v))
			}
			rows.Close()
		}
	}
	slices.Sort(out)
	return out
}

// forgetInstance is an encrypted instance with the number in it, and a handle on it like a running core's.
func forgetInstance(t *testing.T) (string, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	seedForget(t, d)
	return dir, d
}

func forget(t *testing.T, dir, input string, tty bool, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	err := runForget(context.Background(), append([]string{"-data", dir}, args...), strings.NewReader(input), &out, tty)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "333 000") {
		t.Fatalf("the text was printed:\n%s", out.String())
	}
	return out.String()
}

func TestForgetRemovesTheTextEverywhere(t *testing.T) {
	ctx := context.Background()
	dir, d := forgetInstance(t)
	s := memory.New(d, nil)
	book := tasks.NewBook(s, d, "owner", time.UTC, "alice")
	if _, err := book.List(ctx); err != nil {
		t.Fatal(err)
	}
	history := func() string {
		var out []string
		for _, p := range []string{"people/bob.md", "notes/old.md", "notes/gone.md", forgetTask} {
			h, err := s.History(ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %+v", p, h))
		}
		return strings.ReplaceAll(strings.Join(out, "\n"), phone, "[removed]")
	}
	before := history()

	out := forget(t, dir, phone+"\n", false, "-yes")
	for _, want := range []string{"live pages", "old versions of pages", "live tasks", "old versions of tasks", "documents", "activity log", "copies"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if left := found(t, d, "333 000"); len(left) > 0 {
		t.Errorf("still there: %q", left)
	}
	var ok string
	if err := d.QueryRow("pragma integrity_check").Scan(&ok); err != nil || ok != "ok" {
		t.Errorf("integrity: %s %v", ok, err)
	}
	if after := history(); after != before {
		t.Errorf("history changed:\n%s\n%s", before, after)
	}
	list, err := book.List(ctx)
	if err != nil || len(list) != 1 || list[0].Title != "Call [removed] today" {
		t.Errorf("the running core's tasks: %+v %v", list, err)
	}
	ix, err := search.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"zanzibar", "marmalade", "boiler"} {
		if a, err := ix.Search(ctx, word, search.Options{}); err != nil || len(a.Results) == 0 {
			t.Errorf("search %q: %+v %v", word, a, err)
		}
	}
	if a, err := ix.Search(ctx, "333 000 1234", search.Options{}); err != nil || len(a.Results) != 0 {
		t.Errorf("search by the number: %+v %v", a, err)
	}
	r, err := memory.New(d, ix).Recall(ctx, "plumber zanzibar", memory.RecallOptions{Index: ix})
	if err != nil || !strings.Contains(fmt.Sprint(r), "people/bob.md") || strings.Contains(fmt.Sprint(r), "333 000") {
		t.Errorf("recall: %+v %v", r, err)
	}
	if out := forget(t, dir, phone, false, "-yes"); !strings.Contains(out, "found nowhere") {
		t.Errorf("second run:\n%s", out)
	}
}

func TestForgetLeavesNoBytesInTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	seedForget(t, d)
	held := func() (held bool) {
		for _, f := range []string{path, path + "-wal"} {
			b, err := os.ReadFile(f)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			held = held || bytes.Contains(b, []byte("333 000")) || bytes.Contains(b, []byte("333"))
		}
		return held
	}
	if !held() {
		t.Fatal("the test reads the wrong files")
	}
	var out bytes.Buffer
	re, err := forgetPattern(phone, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := forgetIn(context.Background(), d, re, true, nil, &out); err != nil {
		t.Fatal(err)
	}
	// "333" alone too: the full-text index keeps words, not the whole text
	if held() {
		t.Errorf("the file still holds it\n%s", out.String())
	}
}

// A reader of the running core keeps the file from being cleaned: the next run does it, though no row holds the text.
func TestForgetCleansTheFileOnTheNextRunWhenItCouldNot(t *testing.T) {
	dir, d := forgetInstance(t)
	reading, err := d.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reading.Rollback()
	var n int
	if err := reading.QueryRow("select count(*) from docs").Scan(&n); err != nil {
		t.Fatal(err)
	}
	// an error, not a line among others: a script must not take the text for gone
	var out bytes.Buffer
	err = runForget(context.Background(), []string{"-data", dir, "-yes"}, strings.NewReader(phone), &out, false)
	if err == nil || !strings.Contains(err.Error(), "may still hold") || !strings.Contains(out.String(), "out of reach") {
		t.Fatalf("with a reader open: %v\n%s", err, out.String())
	}
	if err := reading.Rollback(); err != nil {
		t.Fatal(err)
	}
	if out := forget(t, dir, phone, false, "-yes"); !strings.Contains(out, "rewritten without it") {
		t.Errorf("second run:\n%s", out)
	}
	if out := forget(t, dir, phone, false, "-yes"); strings.Contains(out, "rewritten without it") {
		t.Errorf("third run:\n%s", out)
	}
}

func TestForgetPreviewChangesNothing(t *testing.T) {
	dir, d := forgetInstance(t)
	before := dump(t, d)
	out := forget(t, dir, phone+"\n", false)
	if !strings.Contains(out, "nothing was changed") || !strings.Contains(out, "-yes") {
		t.Errorf("piped without -yes:\n%s", out)
	}
	if out := forget(t, dir, phone+"\nno\n", true); !strings.Contains(out, "nothing was changed") {
		t.Errorf("terminal, not confirmed:\n%s", out)
	}
	if !slices.Equal(before, dump(t, d)) {
		t.Error("the preview wrote")
	}
	if out := forget(t, dir, "not anywhere at all", false, "-yes"); !strings.Contains(out, "found nowhere") {
		t.Errorf("nowhere:\n%s", out)
	}
	if !slices.Equal(before, dump(t, d)) {
		t.Error("a text found nowhere wrote")
	}
	forget(t, dir, phone+"\nyes\n", true)
	if left := found(t, d, "333 000"); len(left) > 0 {
		t.Errorf("confirmed, still there: %q", left)
	}
}

func TestForgetAnyCaseWithAccents(t *testing.T) {
	ctx := context.Background()
	dir, d := forgetInstance(t)
	s := memory.New(d, nil)
	for _, b := range []string{"# Zoë\n\nÉLODIE Dûpont and élodie dûpont, ok\n", "# Zoë\n\nnobody\n"} {
		if _, err := s.Write(ctx, "notes/accents.md", b, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	if out := forget(t, dir, "Élodie Dûpont", false, "-yes"); !strings.Contains(out, "found nowhere") {
		t.Errorf("exact case:\n%s", out)
	}
	forget(t, dir, "Élodie Dûpont", false, "-yes", "-any-case")
	r, err := s.Revision(ctx, "notes/accents.md", 1)
	if err != nil || !strings.HasSuffix(r.Body, "# Zoë\n\n[removed] and [removed], ok\n") {
		t.Errorf("@1 %q %v", r.Body, err)
	}
}

func TestForgetThatFailsChangesNothing(t *testing.T) {
	dir, d := forgetInstance(t)
	// the activity log comes after the pages, so they are rewritten by the time this fails
	if _, err := d.Exec("create trigger boom before update on activity begin select raise(abort, 'boom'); end"); err != nil {
		t.Fatal(err)
	}
	before := dump(t, d)
	var out bytes.Buffer
	err := runForget(context.Background(), []string{"-data", dir, "-yes"}, strings.NewReader(phone), &out, false)
	if err == nil || strings.Contains(err.Error()+out.String(), "333 000") {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	if !slices.Equal(before, dump(t, d)) {
		t.Error("a failed run changed something")
	}
}

func TestForgetRefusesWhatItMustNotTake(t *testing.T) {
	for _, c := range []struct {
		input string
		args  []string
	}{
		{input: ""}, {input: "   \n"}, {input: "abc\n"}, {input: "remove"},
		{input: phone, args: []string{phone}}, {args: []string{"-" + phone}},
	} {
		var out bytes.Buffer
		err := runForget(context.Background(), append([]string{"-data", t.TempDir()}, c.args...), strings.NewReader(c.input), &out, false)
		if err == nil || strings.Contains(err.Error()+out.String(), "333 000") || strings.Contains(err.Error(), "instance key") {
			t.Errorf("%q %q: %v", c.input, c.args, err)
		}
	}
}

// A key of the index is a name in lower case: a text written so on another page is not that task's, which stays as it is.
func TestForgetLeavesThePagesThatDoNotHoldIt(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	store := memory.New(d, nil)
	book := tasks.NewBook(store, d, "owner", time.UTC, "test")
	ctx := context.Background()
	task, err := book.Add(ctx, tasks.Input{Title: "ask him", About: &[]string{"Mario Rossi"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(ctx, "notes/mail.md", "# Mail\n\nit is mario rossi@example.com\n", "test"); err != nil {
		t.Fatal(err)
	}
	keys := func() (out string) {
		if err := d.QueryRow("select group_concat(key) from task_rels where id = ?", task.ID).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := keys()
	if !strings.Contains(before, "mario rossi") {
		t.Fatalf("the test needs the text in a key: %q", before)
	}
	out := forget(t, dir, "mario rossi", false, "-yes")
	if after := keys(); after != before {
		t.Errorf("the task does not say it and its index went from %q to %q\n%s", before, after, out)
	}
	if doc, err := store.Get(ctx, "notes/mail.md"); err != nil || !strings.Contains(doc.Body, "[removed]@example.com") {
		t.Errorf("the page that says it: %v %v", doc, err)
	}
}

// A database of a few hundred MB does not fit in the memory a connection may take: its temporary copy goes to a file. With
// nowhere to put that file the vacuum fails, which it would not do in memory.
func TestVacuumPutsItsCopyOnDisk(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`create table big (body blob);
		with recursive n(i) as (select 1 union all select i + 1 from n where i < 5000) insert into big select randomblob(2000) from n`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SQLITE_TMPDIR", filepath.Join(t.TempDir(), "missing"))
	if vacuum(t.Context(), d) == nil {
		t.Error("the copy was made in memory")
	}
	t.Setenv("SQLITE_TMPDIR", t.TempDir())
	if err := vacuum(t.Context(), d); err != nil {
		t.Error(err)
	}
	var rows int
	if err := d.QueryRow("select count(*) from big").Scan(&rows); err != nil || rows != 5000 {
		t.Errorf("after the vacuum %d rows, %v", rows, err)
	}
}
