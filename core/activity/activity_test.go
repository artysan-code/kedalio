package activity

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
)

var ctx = context.Background()

func openAt(t *testing.T, path string, mask func(string) string) (*Log, *sql.DB) {
	return openSecret(t, path, mask, nil)
}

func openSecret(t *testing.T, path string, mask func(string) string, secret func(string) bool) (*Log, *sql.DB) {
	t.Helper()
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := New(ctx, d, mask, secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); d.Close() })
	return l, d
}

func open(t *testing.T) (*Log, *sql.DB) {
	t.Helper()
	return openAt(t, filepath.Join(t.TempDir(), "a.db"), nil)
}

func count(t *testing.T, d *sql.DB, where string) int {
	t.Helper()
	var n int
	if err := d.QueryRow("select count(*) from activity where " + where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNCallsGiveNRows(t *testing.T) {
	l, d := open(t)
	for i := 0; i < 300; i++ {
		l.Record(Entry{By: "owner", Tool: "memory_read", Outcome: OK, MS: i})
	}
	l.Flush()
	if n := count(t, d, "1"); n != 300 {
		t.Fatalf("%d rows for 300 calls", n)
	}
}

func TestSecretLookingQuestionStoresNoText(t *testing.T) {
	mask := func(s string) string { return strings.ReplaceAll(s, "hunter2", "***") }
	l, d := openAt(t, filepath.Join(t.TempDir(), "a.db"), mask)
	l.Record(Entry{By: "owner", Tool: "memory_recall", Outcome: Nothing, Question: "what is hunter2 for"})
	l.Record(Entry{By: "owner", Tool: "memory_recall", Outcome: Nothing, Question: "plain question"})
	l.Flush()
	if n := count(t, d, "question like '%hunter2%' or question like '%***%'"); n != 0 {
		t.Fatal("a masked question left text")
	}
	if n := count(t, d, "question is not null"); n != 1 {
		t.Fatalf("%d texts, want the plain one only", n)
	}
	if n := count(t, d, "1"); n != 2 {
		t.Fatalf("%d rows: the call itself is still recorded", n)
	}
}

func TestQuestionIsCut(t *testing.T) {
	l, d := open(t)
	l.Record(Entry{Tool: "memory_recall", Outcome: Nothing, Question: strings.Repeat("é", 500)})
	l.Flush()
	var q string
	if err := d.QueryRow("select question from activity").Scan(&q); err != nil || len([]rune(q)) != QuestionChars {
		t.Fatalf("%d characters, %v", len([]rune(q)), err)
	}
}

func TestSettingsClearWhatTheySay(t *testing.T) {
	l, d := open(t)
	l.Record(Entry{Tool: "memory_recall", Outcome: Nothing, Question: "where is the key"})
	l.Record(Entry{Tool: "memory_read", Outcome: OK})
	l.Flush()
	off := false
	if _, err := l.Set(ctx, Patch{Questions: &off}); err != nil {
		t.Fatal(err)
	}
	if count(t, d, "question is not null") != 0 || count(t, d, "1") != 2 {
		t.Fatal("questions off clears the texts and keeps the rows")
	}
	l.Record(Entry{Tool: "memory_recall", Outcome: Nothing, Question: "again"})
	l.Flush()
	if count(t, d, "question is not null") != 0 {
		t.Fatal("a text was stored with questions off")
	}
	if _, err := l.Set(ctx, Patch{Log: &off}); err != nil {
		t.Fatal(err)
	}
	if count(t, d, "1") != 0 {
		t.Fatal("log off clears the table")
	}
	l.Record(Entry{Tool: "memory_read", Outcome: OK})
	l.Flush()
	if count(t, d, "1") != 0 {
		t.Fatal("a row was written with the log off")
	}
	day := 400
	if _, err := l.Set(ctx, Patch{Days: &day}); err != ErrDays {
		t.Fatalf("400 days: %v", err)
	}
}

func TestAgeAndCapAndQuestionDays(t *testing.T) {
	l, d := open(t)
	now := time.Now()
	l.Now = func() time.Time { return now }
	l.Record(Entry{At: now.Add(-91 * 24 * time.Hour), Tool: "old", Outcome: OK})
	l.Record(Entry{At: now.Add(-10 * 24 * time.Hour), Tool: "q", Outcome: Nothing, Question: "ten days old"})
	l.Record(Entry{At: now.Add(-time.Hour), Tool: "q", Outcome: Nothing, Question: "recent"})
	l.Flush()
	seven := 7
	if _, err := l.Set(ctx, Patch{Days: &seven}); err != nil {
		t.Fatal(err)
	}
	if err := l.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, d, "tool = 'old'") != 0 {
		t.Fatal("a row past 90 days stayed")
	}
	if count(t, d, "question = 'ten days old'") != 0 || count(t, d, "question = 'recent'") != 1 {
		t.Fatal("question texts older than the setting's days are cleared, newer stay")
	}
	if count(t, d, "tool = 'q'") != 2 {
		t.Fatal("clearing a text keeps its row")
	}
	// the cap: more rows than MaxRows, inserted directly
	if _, err := d.Exec(`with recursive n(i) as (select 1 union all select i + 1 from n where i < ?)
		insert into activity (at, by, tool, op, paths, outcome, ms) select ?, 'o', 'bulk', '', '', 'ok', 0 from n`, MaxRows+500, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := l.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, d, "1"); n != MaxRows {
		t.Fatalf("%d rows after the purge, cap %d", n, MaxRows)
	}
}

func TestTwoLogsOnOneDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	a, d := openAt(t, path, nil)
	b, _ := openAt(t, path, nil)
	for i := 0; i < 50; i++ {
		a.Record(Entry{By: "a", Tool: "memory_read", Outcome: OK})
		b.Record(Entry{By: "b", Tool: "memory_read", Outcome: OK})
	}
	a.Flush()
	b.Flush()
	if n := count(t, d, "1"); n != 100 {
		t.Fatalf("%d rows from two writers, want 100", n)
	}
	// a setting made by one is honoured by the other at its next flush, even for rows it queued before
	off := false
	if _, err := a.Set(ctx, Patch{Log: &off}); err != nil {
		t.Fatal(err)
	}
	b.cached.Store(&Settings{Log: true, Questions: true, Days: 90})
	b.Record(Entry{By: "b", Tool: "memory_read", Outcome: OK})
	b.Flush()
	if n := count(t, d, "1"); n != 0 {
		t.Fatalf("%d rows written after another process turned the log off", n)
	}
}

func TestCloseFlushesAndRecordAfterCloseIsHarmless(t *testing.T) {
	l, d := open(t)
	l.Record(Entry{Tool: "memory_read", Outcome: OK})
	l.Close()
	l.Record(Entry{Tool: "memory_read", Outcome: OK})
	if n := count(t, d, "1"); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestFullQueueDropsInsteadOfBlocking(t *testing.T) {
	l, _ := open(t)
	l.mu.Lock() // the writer cannot flush while the lock is held
	done := make(chan struct{})
	go func() {
		for i := 0; i < queueSize*3; i++ {
			l.Record(Entry{Tool: "memory_read", Outcome: OK})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Record blocked on a full queue")
	}
	l.mu.Unlock()
}

func TestUnansweredGroupsByFoldedText(t *testing.T) {
	l, _ := open(t)
	now := time.Now()
	for i, q := range []string{"Où est la clé", "ou est la cle", "OU EST  LA CLE", "something else"} {
		l.Record(Entry{At: now.Add(time.Duration(i) * time.Minute), Tool: "memory_recall", Outcome: Nothing, Question: q})
	}
	g, err := l.Unanswered(ctx, 10)
	if err != nil || len(g) != 2 || g[0].Count != 3 || g[1].Count != 1 {
		t.Fatalf("%+v %v", g, err)
	}
	if g[0].LastDay != now.UTC().Format("2006-01-02") && g[0].LastDay != now.Add(2*time.Minute).UTC().Format("2006-01-02") {
		t.Fatalf("last day %q", g[0].LastDay)
	}
}

// 1.7.0: the previous release must start on this database, so the only change to schema_versions is the new name.
func TestOnlyTheNewNameIsAdded(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`create table schema_versions (name text primary key, version integer not null);
		insert into schema_versions values ('memory', 3), ('search', 2), ('tasks', 4), ('projects', 1), ('upkeep', 1), ('identity', 2)`); err != nil {
		t.Fatal(err)
	}
	before := versions(t, d)
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	after := versions(t, d)
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s moved from %d to %d", k, v, after[k])
		}
	}
	if len(after) != len(before)+1 || after["activity"] != 1 {
		t.Fatalf("schema_versions %v", after)
	}
}

func versions(t *testing.T, d *sql.DB) map[string]int {
	t.Helper()
	rows, err := d.Query("select name, version from schema_versions")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]int{}
	for rows.Next() {
		var n string
		var v int
		if err := rows.Scan(&n, &v); err != nil {
			t.Fatal(err)
		}
		m[n] = v
	}
	return m
}

func BenchmarkRecord(b *testing.B) {
	d, err := db.Open(filepath.Join(b.TempDir(), "b.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	l, err := New(ctx, d, nil, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer l.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Record(Entry{By: "owner", Tool: "memory_read", Paths: []string{"notes/a.md"}, Outcome: OK})
	}
}

func TestSecretRuleKeepsNoText(t *testing.T) {
	secret := func(s string) bool { return strings.Contains(s, "pass"+"word:") || strings.Contains(s, "api_"+"key=") }
	l, d := openSecret(t, filepath.Join(t.TempDir(), "a.db"), nil, secret)
	l.Record(Entry{Tool: "memory_recall", Outcome: Nothing, Question: "pass" + "word: hunter2 quetzal"})
	l.Record(Entry{Tool: "memory_recall", Outcome: Nothing, Question: "the api_" + "key=Abcd" + "1234efgh thing"})
	l.Record(Entry{Tool: "memory_recall", Outcome: Nothing, Question: "plain"})
	l.Flush()
	if n := count(t, d, "question is not null"); n != 1 || count(t, d, "1") != 3 {
		t.Fatalf("%d texts", n)
	}
}

func TestLoweringDaysClearsOlderTextsAtOnce(t *testing.T) {
	l, d := open(t)
	now := time.Now()
	l.Record(Entry{At: now.Add(-10 * 24 * time.Hour), Tool: "q", Outcome: Nothing, Question: "old"})
	l.Record(Entry{At: now.Add(-time.Hour), Tool: "q", Outcome: Nothing, Question: "new"})
	l.Flush()
	three := 3
	if _, err := l.Set(ctx, Patch{Days: &three}); err != nil {
		t.Fatal(err)
	}
	if count(t, d, "question = 'old'") != 0 || count(t, d, "question = 'new'") != 1 {
		t.Fatal("the older text stayed")
	}
}

// The owner asks who used the memory and when: «did Giulia's assistant use it on the 18th?» was the last 1000 calls with
// no way to narrow them.
func TestListNarrowsByClientAndTime(t *testing.T) {
	l, _ := open(t)
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	at := day
	l.Now = func() time.Time { return at }
	for i, c := range []struct {
		by  string
		off time.Duration
	}{
		{"oauth:Claude Code (plugin)", -time.Hour},
		{"oauth:claude.ai (Giulia)", time.Hour},
		{"oauth:Claude Code (plugin)", 2 * time.Hour},
		{"oauth:claude.ai (Giulia)", 25 * time.Hour},
	} {
		at = day.Add(c.off)
		l.Record(Entry{By: c.by, Tool: "memory_read", Outcome: OK, MS: i})
	}
	got := func(f Filter) []int {
		t.Helper()
		rows, err := l.List(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var ms []int
		for _, r := range rows {
			ms = append(ms, r.MS)
		}
		return ms
	}
	if ms := got(Filter{}); len(ms) != 4 || ms[0] != 3 {
		t.Errorf("no filter: %v", ms)
	}
	if ms := got(Filter{By: "CLAUDE.AI"}); len(ms) != 2 || ms[0] != 3 || ms[1] != 1 {
		t.Errorf("by claude.ai: %v", ms)
	}
	if ms := got(Filter{From: day, To: day.AddDate(0, 0, 1)}); len(ms) != 2 || ms[0] != 2 || ms[1] != 1 {
		t.Errorf("the 18th: %v", ms)
	}
	if ms := got(Filter{By: "giulia", From: day, To: day.AddDate(0, 0, 1)}); len(ms) != 1 || ms[0] != 1 {
		t.Errorf("Giulia on the 18th: %v", ms)
	}
	if ms := got(Filter{By: "100%_"}); len(ms) != 0 {
		t.Errorf("a pattern character matched: %v", ms)
	}
	if ms := got(Filter{Limit: 1}); len(ms) != 1 {
		t.Errorf("limit 1: %v", ms)
	}
}

// Every commit makes each other connection drop the pages it holds and tells the memory that something changed, so a
// commit after each call made every reading start from nothing: the log waits, and is whole when it is read.
func TestACallIsNotACommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.db")
	l, d := openAt(t, path, nil)
	watch, err := d.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	version := func() (n int) {
		if err := watch.QueryRowContext(t.Context(), "pragma data_version").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := l.List(t.Context(), Filter{}); err != nil { // what the start itself writes is over
		t.Fatal(err)
	}
	before := version()
	for range 5 {
		l.Record(Entry{By: "alice", Tool: "memory_read", Outcome: "ok"})
		time.Sleep(20 * time.Millisecond)
	}
	if after := version(); after != before {
		t.Errorf("five calls recorded and the database changed: data_version %d, then %d", before, after)
	}
	rows, err := l.List(t.Context(), Filter{})
	if err != nil || len(rows) != 5 {
		t.Errorf("the log read back: %d rows, %v", len(rows), err)
	}
	// a burst does not wait for the minute: half a batch is written at once
	for range batchSize {
		l.Record(Entry{By: "alice", Tool: "memory_read", Outcome: "ok"})
	}
	for end := time.Now().Add(5 * time.Second); count(t, d, "1") < 5+batchSize/2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("a burst of %d calls left %d rows", batchSize, count(t, d, "1")-5)
		}
	}
}
