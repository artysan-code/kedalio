package tasks

import (
	"context"
	"slices"
	"sync"
)

// shelf keeps the tasks as their pages say them from one call to the next. Nearly every call needs all of them (a
// blocker, a ref, a parent may be any task), and parsing every page each time was most of the call and grew with the
// tasks: here a reading parses only the pages written since the one before.
type shelf struct {
	mu sync.Mutex
	at pagesAt
	// paths and tasks go together, in the order of the paths; full says they were read once.
	paths []string
	tasks []Task
	full  bool
	// parsed counts the pages parsed so far; the tests hold a reading to what changed.
	parsed int
}

// pagesAt is how far a reading of the pages goes: the last row of `revisions`, where every write, move, removal and
// restore of a page adds one, whichever process or version of Kedalio makes it; and the epoch, moved by what changes a
// page and adds no row (a redaction, a stamp). `pragma data_version` would not do: every commit moves it, and the
// activity log commits after the calls.
type pagesAt struct{ row, epoch int64 }

// List is every task, in the order of their ids. The slice is the caller's to sort or cut; what the tasks hold (labels,
// relations) is shared with the next caller, so nobody changes it in place.
func (b *Book) List(ctx context.Context) ([]Task, error) {
	s := &b.shelf
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := b.restock(ctx); err != nil {
		return nil, err
	}
	return slices.Clone(s.tasks), nil
}

// restock brings the shelf up to date; its lock is held. A failure leaves it as it was.
func (b *Book) restock(ctx context.Context) error {
	s := &b.shelf
	// read before the pages: a write that lands in between is read twice, never missed
	var now pagesAt
	if err := b.DB.QueryRowContext(ctx, `select coalesce((select max(rowid) from revisions), 0),
		(select n from asof_epoch where id = 1)`).Scan(&now.row, &now.epoch); err != nil {
		return err
	}
	switch {
	case !s.full || now.epoch != s.at.epoch || now.row < s.at.row:
		rows, err := b.taskRows(ctx)
		if err != nil {
			return err
		}
		s.paths, s.tasks = make([]string, 0, len(rows)), make([]Task, 0, len(rows))
		for _, r := range rows {
			s.put(r.Path, r.Body, b.Me)
		}
		s.full = true
	case now.row > s.at.row:
		rows, err := b.taskRowsSince(ctx, s.at.row)
		if err != nil {
			return err
		}
		for _, r := range rows {
			s.put(r.Path, r.Body, b.Me)
		}
	}
	s.at = now
	return nil
}

// put sets the task of a page, in its place; a body that is no task (a page removed has none) takes it off.
func (s *shelf) put(path, body, me string) {
	i, found := slices.BinarySearch(s.paths, path)
	var t *Task
	if body != "" {
		s.parsed++
		t = FromFile(body, me)
	}
	switch {
	case t == nil && found:
		s.paths, s.tasks = slices.Delete(s.paths, i, i+1), slices.Delete(s.tasks, i, i+1)
	case t != nil && found:
		s.tasks[i] = *t
	case t != nil:
		s.paths, s.tasks = slices.Insert(s.paths, i, path), slices.Insert(s.tasks, i, *t)
	}
}

type taskRow struct{ Path, Body string }

// taskRowsSince are the task pages written after a row of `revisions`, each once, as they are now: an empty body for
// one that is gone. `not indexed` holds SQLite to the rows after that one instead of every revision of every task.
func (b *Book) taskRowsSince(ctx context.Context, row int64) ([]taskRow, error) {
	return b.rows(ctx, `select w.path, coalesce(d.body, '') from (select distinct path from revisions not indexed
			where rowid > ? and path >= 'tasks/t-' and path < 'tasks/t.' and path not like 'tasks/%/%') w
		left join docs d on d.path = w.path and d.deleted = 0 order by w.path`, row)
}

func (b *Book) rows(ctx context.Context, query string, args ...any) ([]taskRow, error) {
	rows, err := b.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []taskRow
	for rows.Next() {
		var r taskRow
		if err := rows.Scan(&r.Path, &r.Body); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
