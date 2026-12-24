package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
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
	keep int // the copies to keep in dir after a good one; 0: dir belongs to the owner's rotation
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

// FallbackCopyDir and FallbackKeep: without a backup folder the copy goes beside the data and nothing else rotates it.
const (
	FallbackCopyDirName = "before-migration"
	FallbackKeep        = 3
)

// ArmCopyBeforeMigrating is CopyBeforeMigrating for a core or a command on the data folder: the copy goes to backupDir
// (the owner's folder, rotated by the backup loop), or without one to before-migration/ in data, which is rotated here
// to the newest FallbackKeep once a copy is made.
func ArmCopyBeforeMigrating(ctx context.Context, d *sql.DB, data, backupDir string, key []byte, logf func(file string)) error {
	dir, keep := backupDir, 0
	if dir == "" {
		dir, keep = filepath.Join(data, FallbackCopyDirName), FallbackKeep
	}
	if err := CopyBeforeMigrating(ctx, d, dir, key, logf); err != nil {
		return err
	}
	if v, ok := guards.Load(d); ok {
		v.(*guard).keep = keep
	}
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
	for errors.Is(err, ErrCopying) {
		// another process of the owner's is at the same upgrade: its copy is soon done, this one still needs its own
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		path, err = Backup(ctx, d, g.dir, g.key, time.Now())
	}
	if err != nil {
		return fmt.Errorf("copy of the database before the migration, into %s: %w (nothing was migrated and an older Kedalio still opens the database; fix that folder, or unset the backup folder so the copy goes to %s/ in the data folder)", g.dir, err, FallbackCopyDirName)
	}
	g.done = true
	guards.Delete(d)
	if g.keep > 0 {
		if err := Rotate(g.dir, g.keep, time.Now()); err != nil {
			slog.Warn("rotating the copies made before migrations", "dir", g.dir, "err", err)
		}
	}
	if g.logf != nil {
		g.logf(filepath.Base(path))
	}
	return nil
}
