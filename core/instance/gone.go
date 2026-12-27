package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kedalio/core/db"
)

// OwnBackupsDir is the folder in the data folder where a local install keeps its daily copies when the owner named none.
// Not «backups»: that is a server's folder (compose.yaml), and a rotation at the local number would eat its copies.
const OwnBackupsDir = "daily-backups"

// gone refuses to start an empty memory where one was: the person would see nothing of theirs, and the copies of the
// empty one would in time rotate the good ones away. Signs are copies of a database or a log left beside it; the key
// alone is not one, it may be there before the first start. Copies that are only in the S3 store are not seen: that would
// take the network at every first start (docs/install.md says so).
func (o Options) gone() error {
	var newest, left, ahead string
	now := time.Now()
	var made time.Time
	for _, dir := range []string{o.BackupDir, filepath.Join(o.Data, OwnBackupsDir), filepath.Join(o.Data, db.FallbackCopyDirName)} {
		copies, err := db.Copies(dir)
		if err != nil {
			return fmt.Errorf("not started: there is no memory in %s, and the folder of its copies cannot be read: %w", o.Data, err)
		}
		for _, c := range copies {
			t, _ := db.CopyTime(c)
			if db.ClockInDoubt(c, now) {
				ahead = c
			}
			if db.FromTheFuture(c, now) {
				t = time.Time{} // made while the clock was wrong: it is the one to go back to only when it is alone
			}
			if newest == "" || t.After(made) {
				newest, made = c, t
			}
		}
	}
	for _, name := range []string{"core.db-wal", "core.db-journal"} {
		if _, err := os.Lstat(filepath.Join(o.Data, name)); err == nil {
			left = name
		}
	}
	file := filepath.Join(o.Data, "core.db")
	if newest == "" && left == "" {
		return nil
	}
	// another process making the first database has its log, and soon its copies, only after core.db: look once more
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if newest == "" {
		return fmt.Errorf("not started: the file of the memory, %s, is missing, but %s is still beside it. Nothing was changed. "+
			"Put core.db back if you have it. To start with an empty memory instead, use a new data folder", file, left)
	}
	var doubt string
	if ahead != "" && ahead != newest && db.FromTheFuture(ahead, now) {
		doubt = fmt.Sprintf(" %s is dated after this computer's clock: if the clock is behind, that one is the newest, so check the clock before you choose.", ahead)
	}
	return fmt.Errorf("not started: the file of the memory, %s, is missing. Nothing was changed. The newest copy is %s.%s "+
		"To get the memory back: move core.db-wal, core.db-shm and core.db-journal elsewhere if they are there, copy that file to %s, "+
		"leave the file kek where it is, and start again. If kek is missing too, the recovery code opens the copy (docs/troubleshooting.md). "+
		"To start with an empty memory instead, use a new data folder, and a backup folder that holds no copies", file, newest, doubt, file)
}
