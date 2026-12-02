package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"time"
)

// guard is the copy a database takes before its first pending migration step, once per process.
type guard struct {
	mu   sync.Mutex
	done bool
	dir  string
	key  []byte
	logf func(file string)
}

var guards sync.Map // *sql.DB -> *guard

// CopyBeforeMigrating arranges that the first Migrate on d with a pending step, in any package, first writes a tagged,
// checked copy of d into dir (Backup, the same as the periodic ones), and that no step runs if the copy fails: an older
// binary then still has the untouched database. It must be called before the first Migrate. A database with no
// versions yet is a new one, there is nothing to lose, and gets no copy. logf, when set, is told the copy's file name.
func CopyBeforeMigrating(ctx context.Context, d *sql.DB, dir string, key []byte, logf func(file string)) error {
	// decided now, not at the first step: once the first package has migrated, a new database looks like an old one
	var n int
	err := d.QueryRowContext(ctx,
		"select count(*) from sqlite_master where type = 'table' and name = 'schema_versions'").Scan(&n)
	if err != nil {
		return err
	}
	if n == 1 {
		if err := d.QueryRowContext(ctx, "select count(*) from schema_versions").Scan(&n); err != nil {
			return err
		}
	}
	if n == 0 {
		return nil
	}
	guards.Store(d, &guard{dir: dir, key: key, logf: logf})
	return nil
}

// beforeStep runs the copy if d has a guard that has not run yet.
func beforeStep(ctx context.Context, d *sql.DB) error {
	v, ok := guards.Load(d)
	if !ok {
		return nil
	}
	g := v.(*guard)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.done {
		return nil
	}
	path, err := Backup(ctx, d, g.dir, g.key, time.Now())
	if err != nil {
		return fmt.Errorf("copy of the database before the migration: %w (nothing was migrated; an older Kedalio still opens the database)", err)
	}
	g.done = true
	if g.logf != nil {
		g.logf(filepath.Base(path))
	}
	return nil
}
