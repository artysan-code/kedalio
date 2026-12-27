package instance

import (
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// asofFile is a snapshot of a past day, or what SQLite leaves beside one: an encrypted copy of the memory. No version
// makes them any more, and one that crashed left them in asof/.
var asofFile = regexp.MustCompile(`^asof-[0-9a-f]{16}\.db(-wal|-shm)?$`)

// asofAge is how old one must be: a younger one may be a running older core's (its snapshots lived an hour at most).
const asofAge = 70 * time.Minute

// sweepAsOf removes those files, and asof/ once it is empty. A link in their place is left alone.
func sweepAsOf(data string) {
	dir := filepath.Join(data, "asof")
	if i, err := os.Lstat(dir); err != nil || !i.IsDir() {
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.Type().IsRegular() || !asofFile.MatchString(e.Name()) {
			continue
		}
		if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > asofAge {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	os.Remove(dir) // only an empty one goes
}
