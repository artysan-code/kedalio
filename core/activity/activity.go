// Package activity is the small log of what the core's clients read and wrote: who, which tool, which operation, the
// pages touched, how it ended and how long it took, never the arguments or the text of a page (ADR 0009). The one text it
// may keep is the question of a recall the memory had no answer for, masked, cut, for a limited time, and the owner can
// turn it off.
//
// Recording never slows or fails a call: Record only puts the entry in a bounded queue (dropped when full) and one
// goroutine writes the queue in batches. The log lives in the encrypted database and so in its backups.
package activity

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"kedalio/core/db"
)

// steps are the tables of the package under the name "activity", appended to and never edited: no other package's
// migration is touched, so the previous release still starts on a database this one has opened.
var steps = []string{
	`create table activity (
  id integer primary key, at integer not null, by text not null, tool text not null, op text not null,
  paths text not null, outcome text not null, ms integer not null, question text);
create index activity_at on activity (at);
create table activity_settings (k text primary key, v text not null);`,
}

// Migrate brings the log's tables up to date.
func Migrate(ctx context.Context, d *sql.DB) error { return db.Migrate(ctx, d, "activity", steps) }

// The outcomes of a call.
const (
	OK      = "ok"
	Refused = "refused"
	Failed  = "error"
	Nothing = "nothing" // a recall that found nothing relevant
)

const (
	// MaxRows is the most rows kept; MaxAge how long a row is kept; MaxPaths how many pages one row names; QuestionChars
	// how long a stored question is.
	MaxRows       = 50000
	MaxAge        = 90 * 24 * time.Hour
	MaxPaths      = 3
	QuestionChars = 200

	queueSize = 1024
	batchSize = 256
	// flushEvery is long on purpose: a commit makes every other connection forget the pages it holds, and with one after
	// each call nothing read was ever read again from memory. A crash loses at most this much of the log.
	flushEvery   = time.Minute
	purgeEvery   = 10 * time.Minute
	pathChars    = 200
	unansweredN  = 5000
	DefaultLimit = 50
)

// Entry is one call. Question is the raw text of a recall that found nothing: Record masks it and keeps none when the
// mask would change it.
type Entry struct {
	At       time.Time
	By, Tool string
	Op       string
	Paths    []string
	Outcome  string
	MS       int
	Question string
}

// Settings are the owner's choices: Log keeps the rows at all, Questions keeps the text of the unanswered ones for Days.
type Settings struct {
	Log       bool `json:"log"`
	Questions bool `json:"questions"`
	Days      int  `json:"days"`
}

// Defaults are the settings of a database that never chose.
var Defaults = Settings{Log: true, Questions: true, Days: 90}

// Log is the log of one database. Several processes may share the database, each with its own Log.
type Log struct {
	db     *sql.DB
	mask   func(string) string
	secret func(string) bool
	// Now is the clock; time.Now when nil.
	Now func() time.Time

	queue  chan Entry
	wake   chan struct{}
	done   chan struct{}
	wg     sync.WaitGroup
	closed atomic.Bool
	warn   sync.Once
	// mu keeps a flush and a purge from running with a settings change that clears the table
	mu sync.Mutex

	// cached is what Record decides on without touching the database; the flusher refreshes it, a change made here sets it
	cached atomic.Pointer[Settings]
	// written counts the rows since the last purge, lastPurge is when it ran
	written   int
	lastPurge time.Time
}

// New migrates the tables and starts the writer. mask hides secrets in a path; secret says whether a question looks like
// one (the rules of the memory's own writes, and stricter): such a question keeps no text. Either may be nil.
func New(ctx context.Context, d *sql.DB, mask func(string) string, secret func(string) bool) (*Log, error) {
	if err := Migrate(ctx, d); err != nil {
		return nil, err
	}
	l := &Log{db: d, mask: mask, secret: secret, queue: make(chan Entry, queueSize), wake: make(chan struct{}, 1), done: make(chan struct{})}
	s, err := l.Settings(ctx)
	if err != nil {
		return nil, err
	}
	l.cached.Store(&s)
	l.lastPurge = l.now().Add(-purgeEvery)
	l.wg.Add(1)
	go l.run()
	return l, nil
}

// SetSecret sets the rule that keeps a question's text out (mcp.New does, with the memory's own); before any call is recorded.
func (l *Log) SetSecret(f func(string) bool) { l.secret = f }

func (l *Log) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Enabled is whether a call is worth recording: false when the owner turned the log off (as this process last knew).
func (l *Log) Enabled() bool { return l != nil && !l.closed.Load() && l.cached.Load().Log }

// Record queues an entry. It never blocks and never fails: a full queue drops it.
func (l *Log) Record(e Entry) {
	if !l.Enabled() {
		return
	}
	s := l.cached.Load()
	if e.At.IsZero() {
		e.At = l.now()
	}
	e.Question = l.cleanQuestion(e.Question, s.Questions)
	e.Paths = l.cleanPaths(e.Paths)
	select {
	case l.queue <- e:
	default:
		return
	}
	if len(l.queue) >= batchSize/2 {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}

// cleanQuestion is the text to keep: none when the owner turned questions off or the mask changes it (it held a secret,
// and a cut of the masked text would still be a guess at the rest), else cut to QuestionChars.
func (l *Log) cleanQuestion(q string, keep bool) string {
	q = strings.TrimSpace(q)
	if q == "" || !keep {
		return ""
	}
	if l.mask != nil && l.mask(q) != q || l.secret != nil && l.secret(q) {
		return ""
	}
	if utf8.RuneCountInString(q) > QuestionChars {
		q = string([]rune(q)[:QuestionChars])
	}
	return q
}

func (l *Log) cleanPaths(in []string) []string {
	var out []string
	for _, p := range in {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if l.mask != nil {
			p = l.mask(p)
		}
		if utf8.RuneCountInString(p) > pathChars {
			p = string([]rune(p)[:pathChars])
		}
		if out = append(out, p); len(out) == MaxPaths {
			break
		}
	}
	return out
}

// run is the one writer: it takes what is queued, writes it in batches, and every tick refreshes the settings another
// process may have changed and purges now and then.
func (l *Log) run() {
	defer l.wg.Done()
	tick := time.NewTicker(flushEvery)
	defer tick.Stop()
	for {
		select {
		case <-l.done:
			l.flush()
			return
		case <-l.wake:
			l.flush()
		case <-tick.C:
			l.refresh()
			l.flush()
		}
	}
}

func (l *Log) refresh() {
	if s, err := l.Settings(context.Background()); err == nil {
		l.cached.Store(&s)
	}
}

// Flush writes what is queued now; Close does it too. Tests use it to read their own writes.
func (l *Log) Flush() { l.flush() }

// flush writes the queue in batches, each in one transaction that reads the settings first: a row queued before another
// process turned the log off is dropped, not written.
func (l *Log) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for {
		var batch []Entry
	fill:
		for len(batch) < batchSize {
			select {
			case e := <-l.queue:
				batch = append(batch, e)
			default:
				break fill
			}
		}
		if len(batch) == 0 {
			break
		}
		if err := l.write(batch); err != nil {
			l.warn.Do(func() { slog.Warn("the activity log could not be written; calls go on unrecorded", "err", err) })
		}
	}
	if l.written >= 5000 || l.now().Sub(l.lastPurge) >= purgeEvery {
		if err := l.purge(context.Background()); err != nil {
			l.warn.Do(func() { slog.Warn("the activity log could not be purged", "err", err) })
		}
	}
}

func (l *Log) write(batch []Entry) error {
	ctx := context.Background()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	s, err := settingsOf(ctx, tx)
	if err != nil {
		return err
	}
	l.cached.Store(&s)
	if !s.Log {
		return nil
	}
	st, err := tx.PrepareContext(ctx, "insert into activity (at, by, tool, op, paths, outcome, ms, question) values (?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer st.Close()
	for _, e := range batch {
		var q any
		if e.Question != "" && s.Questions {
			q = e.Question
		}
		if _, err := st.ExecContext(ctx, e.At.UnixMilli(), e.By, e.Tool, e.Op, strings.Join(e.Paths, "\n"), e.Outcome, e.MS, q); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.written += len(batch)
	return nil
}

// Purge drops the rows past their age and past the cap, and clears the question texts older than the setting's days.
func (l *Log) Purge(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.purge(ctx)
}

func (l *Log) purge(ctx context.Context) error {
	now := l.now()
	l.written, l.lastPurge = 0, now
	s, err := l.Settings(ctx)
	if err != nil {
		return err
	}
	if _, err := l.db.ExecContext(ctx, "delete from activity where at < ?", now.Add(-MaxAge).UnixMilli()); err != nil {
		return err
	}
	if _, err := l.db.ExecContext(ctx, "delete from activity where id <= (select max(id) from activity) - ?", MaxRows); err != nil {
		return err
	}
	_, err = l.db.ExecContext(ctx, "update activity set question = null where question is not null and at < ?",
		now.Add(-time.Duration(s.Days)*24*time.Hour).UnixMilli())
	return err
}

// Close writes what is queued and stops the writer.
func (l *Log) Close() error {
	if l == nil || !l.closed.CompareAndSwap(false, true) {
		return nil
	}
	close(l.done)
	l.wg.Wait()
	return nil
}

func settingsOf(ctx context.Context, q interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}) (Settings, error) {
	s := Defaults
	rows, err := q.QueryContext(ctx, "select k, v from activity_settings")
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return s, err
		}
		switch k {
		case "log":
			s.Log = v == "1"
		case "questions":
			s.Questions = v == "1"
		case "days":
			if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 365 {
				s.Days = n
			}
		}
	}
	return s, rows.Err()
}

// Settings are the current choices.
func (l *Log) Settings(ctx context.Context) (Settings, error) { return settingsOf(ctx, l.db) }

// Patch is a change of settings: the fields given.
type Patch struct {
	Log       *bool
	Questions *bool
	Days      *int
}

// ErrDays is the refusal of a number of days outside 1 to 365.
var ErrDays = errors.New("days is a whole number, 1 to 365")

// Set applies a patch. Turning the log off clears the table; turning questions off clears the stored texts.
func (l *Log) Set(ctx context.Context, p Patch) (Settings, error) {
	if p.Days != nil && (*p.Days < 1 || *p.Days > 365) {
		return Settings{}, ErrDays
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()
	put := func(k, v string) error {
		_, err := tx.ExecContext(ctx, "insert into activity_settings (k, v) values (?, ?) on conflict (k) do update set v = excluded.v", k, v)
		return err
	}
	if p.Log != nil {
		if err := put("log", b(*p.Log)); err != nil {
			return Settings{}, err
		}
		if !*p.Log {
			if _, err := tx.ExecContext(ctx, "delete from activity"); err != nil {
				return Settings{}, err
			}
		}
	}
	if p.Questions != nil {
		if err := put("questions", b(*p.Questions)); err != nil {
			return Settings{}, err
		}
		if !*p.Questions {
			if _, err := tx.ExecContext(ctx, "update activity set question = null"); err != nil {
				return Settings{}, err
			}
		}
	}
	if p.Days != nil {
		if err := put("days", strconv.Itoa(*p.Days)); err != nil {
			return Settings{}, err
		}
		// a shorter time clears the older texts at once
		if _, err := tx.ExecContext(ctx, "update activity set question = null where question is not null and at < ?",
			l.now().Add(-time.Duration(*p.Days)*24*time.Hour).UnixMilli()); err != nil {
			return Settings{}, err
		}
	}
	s, err := settingsOf(ctx, tx)
	if err != nil {
		return Settings{}, err
	}
	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	l.cached.Store(&s)
	// what is queued was recorded under the old choice
	for drained := false; !drained; {
		select {
		case <-l.queue:
		default:
			drained = true
		}
	}
	return s, nil
}

// Row is a row of the log as the owner reads it.
type Row struct {
	At      string   `json:"at"`
	By      string   `json:"by"`
	Tool    string   `json:"tool"`
	Op      string   `json:"op,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Outcome string   `json:"outcome"`
	MS      int      `json:"ms"`
	Q       string   `json:"question,omitempty"`
}

// Filter narrows List. By is part of the client's name, any case; From and To bound the time, To excluded; a zero one
// does not bound. Limit is DefaultLimit when not above 0.
type Filter struct {
	By       string
	From, To time.Time
	Limit    int
}

// List is the newest rows first.
func (l *Log) List(ctx context.Context, f Filter) ([]Row, error) {
	l.Flush()
	if f.Limit <= 0 {
		f.Limit = DefaultLimit
	}
	where, args := []string{"1"}, []any{}
	if f.By != "" {
		// instr, not like: a % or _ in the name is the name's
		where, args = append(where, "instr(lower(by), lower(?)) > 0"), append(args, f.By)
	}
	if !f.From.IsZero() {
		where, args = append(where, "at >= ?"), append(args, f.From.UnixMilli())
	}
	if !f.To.IsZero() {
		where, args = append(where, "at < ?"), append(args, f.To.UnixMilli())
	}
	rows, err := l.db.QueryContext(ctx, "select at, by, tool, op, paths, outcome, ms, coalesce(question, '') from activity where "+
		strings.Join(where, " and ")+" order by id desc limit ?", append(args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Row{}
	for rows.Next() {
		var r Row
		var at int64
		var paths string
		if err := rows.Scan(&at, &r.By, &r.Tool, &r.Op, &paths, &r.Outcome, &r.MS, &r.Q); err != nil {
			return nil, err
		}
		r.At = time.UnixMilli(at).UTC().Format(time.RFC3339)
		if paths != "" {
			r.Paths = strings.Split(paths, "\n")
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Group is a question asked more than once, equal after folding case and accents.
type Group struct {
	Question string `json:"question"`
	Count    int    `json:"count"`
	LastDay  string `json:"last_day"`
}

// Fold is a question as compared: lower case, no accents, single spaces.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Unanswered is the questions the memory had no answer for, the most asked first, then the latest.
func (l *Log) Unanswered(ctx context.Context, limit int) ([]Group, error) {
	l.Flush()
	if limit <= 0 {
		limit = DefaultLimit
	}
	rows, err := l.db.QueryContext(ctx, "select at, question from activity where question is not null order by id desc limit ?", unansweredN)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	index := map[string]int{}
	out := []Group{}
	for rows.Next() {
		var at int64
		var q string
		if err := rows.Scan(&at, &q); err != nil {
			return nil, err
		}
		key := Fold(q)
		if i, ok := index[key]; ok {
			out[i].Count++
			continue
		}
		index[key] = len(out)
		// newest first: the first row of a group is its last asking
		out = append(out, Group{Question: q, Count: 1, LastDay: time.UnixMilli(at).UTC().Format("2006-01-02")})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// a stable sort keeps the latest first among equal counts
	slices.SortStableFunc(out, func(x, y Group) int { return y.Count - x.Count })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
