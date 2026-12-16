package memory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kedalio/core/db"
	"kedalio/core/memory/search"
)

// The memory as it was at the end of a day. Only `revisions` holds the past, so a snapshot is a second, temporary
// database filled from it: for each page the highest revision written before the day ended, unless that one is a
// deletion. Recall runs over the snapshot unchanged (a Store, an Index, the tasks' tables), so what it answers for a past
// day is what it would have answered then, minus the meaning lane (no vectors are kept for a past text) and the
// collections' documents (they are not in the revisions).
//
// "Highest revision", not "latest by time": SetStamps rewrites the time of a page's current revision, so the time can go
// back as the revision grows, and the revision is what the page was last.

// ErrNothingYet is the answer for a day before the first revision.
var ErrNothingYet = errors.New("nothing was kept yet on that day")

// ErrAsOfDay is a day the memory cannot be read as of: not a date, or a day that has not come.
type ErrAsOfDay struct{ Msg string }

func (e ErrAsOfDay) Error() string { return e.Msg }

// AsOfEnd is the end of the day (YYYY-MM-DD, in zone): the first moment of the next day. A day that is not a date, or
// after today, is an ErrAsOfDay.
func AsOfEnd(day string, zone *time.Location, now time.Time) (time.Time, error) {
	if zone == nil {
		zone = time.UTC
	}
	start, err := time.ParseInLocation(dayLayout, day, zone)
	if err != nil || start.Format(dayLayout) != day {
		return time.Time{}, ErrAsOfDay{fmt.Sprintf("%q is not a day (YYYY-MM-DD)", day)}
	}
	if now.IsZero() {
		now = time.Now()
	}
	if day > now.In(zone).Format(dayLayout) {
		return time.Time{}, ErrAsOfDay{fmt.Sprintf("%s has not come yet", day)}
	}
	return start.AddDate(0, 0, 1), nil
}

// Snapshot is the memory at the end of one day, read only: nothing may write to it.
type Snapshot struct {
	Store *Store
	Index *search.Index
	// DB holds the tasks' tables too, as they were.
	DB *sql.DB
	// Day and Zone say which day this is; End is the first moment after it.
	Day  string
	Zone *time.Location
	End  time.Time
	// Pages is how many pages (tasks included) it holds.
	Pages int
	// Built is how long the build took.
	Built time.Duration
}

// AsOfBuild says how a snapshot is made beyond the memory's own tables.
type AsOfBuild struct {
	// Prepare migrates the other tables the recall reads (the tasks') in the snapshot, before any page is put in.
	Prepare func(ctx context.Context, d *sql.DB) error
	// Tasks indexes the task pages, as it does in the live store.
	Tasks TaskIndexer
}

const stampLayout = "2006-01-02T15:04:05.000Z"

// buildAsOf makes the snapshot of s at the end of the day in a new encrypted database file at file, with a random key
// kept only in memory: the file holds the owner's text as it was, and nothing readable of it stays on disk.
func (s *Store) buildAsOf(ctx context.Context, file string, b AsOfBuild, day string, zone *time.Location, now time.Time) (snap *Snapshot, err error) {
	began := time.Now()
	end, err := AsOfEnd(day, zone, now)
	if err != nil {
		return nil, err
	}
	cutoff := end.UTC().Format(stampLayout)
	var n int
	if err := s.db.QueryRowContext(ctx, "select count(*) from (select 1 from revisions where at < ? limit 1)", cutoff).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNothingYet
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	d, err := db.OpenEncrypted(file, key)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			d.Close()
			removeDB(file)
		}
	}()
	// the snapshot is read by recall from a few goroutines at most, and one connection is the data_version probe
	d.SetMaxOpenConns(4)
	if err := Migrate(ctx, d); err != nil {
		return nil, err
	}
	ix, err := search.New(ctx, d)
	if err != nil {
		return nil, err
	}
	if b.Prepare != nil {
		if err := b.Prepare(ctx, d); err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `select r.path, r.rev, r.at, r.by, r.body,
		(select min(m.at) from revisions m where m.path = r.path and m.at < ?)
		from revisions r join (select path, max(rev) top from revisions where at < ? group by path) x
		on r.path = x.path and r.rev = x.top where r.op != 'delete' order by r.path`, cutoff, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	pages := 0
	for rows.Next() {
		var path, at, by, body, created string
		var rev int
		if err := rows.Scan(&path, &rev, &at, &by, &body, &created); err != nil {
			return nil, err
		}
		title := TitleOf(path, body)
		task, taskID := isTaskPage(path), taskIDRe.MatchString(path)
		var kind sql.NullString
		switch {
		case taskID:
			kind = sql.NullString{String: string(KindTask), Valid: true}
		case !task:
			k, _ := WithKind(path, body, s.Areas, nil)
			kind = sql.NullString{String: string(k.Kind), Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `insert into docs (path, title, body, rev, created, updated, by, deleted, kind)
			values (?, ?, ?, ?, ?, ?, ?, 0, ?)`, path, title, body, rev, created, at, by, kind); err != nil {
			return nil, err
		}
		if err := setLinks(ctx, tx, path, body); err != nil {
			return nil, err
		}
		switch {
		case taskID && b.Tasks != nil:
			err = b.Tasks.IndexTask(ctx, tx, path, body)
		case !task:
			err = ix.IndexPage(ctx, tx, path, title, indexedBody(body))
		}
		if err != nil {
			return nil, err
		}
		pages++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	st := New(d, ix)
	st.Areas = s.Areas
	return &Snapshot{Store: st, Index: ix, DB: d, Day: day, Zone: zone, End: end, Pages: pages, Built: time.Since(began)}, nil
}

// asofSteps is the table that says the past was changed: one row, bumped in the transaction of a redaction or of a stamp,
// so that every process sees it. It has its own migration name (not a step of the memory's), so the release before still
// starts on a database that has it.
var asofSteps = []string{`create table if not exists asof_epoch (id integer primary key check (id = 1), n integer not null);
insert or ignore into asof_epoch (id, n) values (1, 0);`}

func migrateAsOf(ctx context.Context, d *sql.DB) error { return db.Migrate(ctx, d, "asof", asofSteps) }

func bumpEpoch(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "update asof_epoch set n = n + 1 where id = 1")
	return err
}

// epoch is how many times the past was changed; an error when it cannot be read (a database not yet migrated).
func (s *Store) epoch(ctx context.Context) (uint64, error) {
	var n uint64
	err := s.db.QueryRowContext(ctx, "select n from asof_epoch where id = 1").Scan(&n)
	return n, err
}

// removeDB deletes a database file and the files the log and the shared index leave beside it.
func removeDB(file string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(file + suffix)
	}
}

// asofDir is the folder under the data folder where the snapshots' files live.
func asofDir(data string) string { return filepath.Join(data, "asof") }
