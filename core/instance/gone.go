package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"kedalio/core/db"
)

// gone refuses to start an empty memory where one was: the person would see nothing of theirs, and the copies of the
// empty one would in time rotate the good ones away. Signs are copies of a database or a log left beside it; the key
// alone is not one, it may be there before the first start. Without core.db and without any of them it gives nil, and so
// does a folder whose only copies are off this disk: finding those would take the network at every start.
func (o Options) gone() error {
	var where, newest string
	n := 0
	for _, dir := range []string{o.BackupDir, filepath.Join(o.Data, "backups"), filepath.Join(o.Data, db.FallbackCopyDirName)} {
		if dir == "" {
			continue
		}
		copies, err := db.Copies(dir)
		if err != nil {
			return fmt.Errorf("there is no core.db and %s cannot be read for copies of it: %w", dir, err)
		}
		if len(copies) > 0 && filepath.Base(copies[len(copies)-1]) > newest {
			where, newest, n = dir, filepath.Base(copies[len(copies)-1]), len(copies)
		}
	}
	var left string
	for _, name := range []string{"core.db-wal", "core.db-journal"} {
		if _, err := os.Lstat(filepath.Join(o.Data, name)); err == nil {
			left = name
		}
	}
	if newest == "" && left == "" {
		return nil
	}
	// another process making the first database has its log, and soon its copies, only after core.db: look once more
	if _, err := os.Stat(filepath.Join(o.Data, "core.db")); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if newest == "" {
		return fmt.Errorf("the memory in %s is gone: core.db is missing but %s is still there. Nothing was started or changed. "+
			"Put core.db back, or restore a copy into a new, empty folder (docs/local.md, «Restoring a backup»). "+
			"To start an empty memory on purpose, use a new, empty data folder", o.Data, left)
	}
	return fmt.Errorf("the memory in %s is gone: core.db is missing. Nothing was started or changed. "+
		"Encrypted copies of it (%d) are in %s, the newest is %s. To get it back: move any core.db-wal, core.db-shm and core.db-journal "+
		"out of %s, copy that file there as core.db, leave the kek file where it is, and start again (docs/local.md, «Restoring a backup»). "+
		"To start an empty memory on purpose, first move the copies somewhere else", o.Data, n, where, newest, o.Data)
}
