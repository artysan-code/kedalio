package offsite

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/offsite/fakes3"
)

// A copy dated after now was made while the clock was wrong: it takes no good copy's place in the store, it is not removed,
// and it does not pass for the newest one.
func TestACopyFromTheFutureTakesNoPlaceInTheStore(t *testing.T) {
	f := fakes3.New(t)
	u := &Uploader{Client: clientFor(f), Keep: 2}
	dir := t.TempDir()
	base := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	future := time.Now().AddDate(1, 0, 0)
	futureKey := DefaultPrefix + "core-" + future.UTC().Format("20060102T150405Z") + ".db"
	copyFile(t, dir, base, "a")
	copyFile(t, dir, base.AddDate(0, 0, 1), "b")
	copyFile(t, dir, future, "wrong clock")
	sync := func() {
		t.Helper()
		if _, err := u.Sync(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	want := []string{DefaultPrefix + "core-20261101T030000Z.db", DefaultPrefix + "core-20261102T030000Z.db", futureKey}
	if got := f.Keys(); !slices.Equal(got, want) {
		t.Fatalf("keys %v", got)
	}
	if got := u.State().NewestCopy; !got.Equal(base.AddDate(0, 0, 1)) {
		t.Fatalf("newest %v", got)
	}
	// the store goes on taking copies, and the local folder losing the future one does not remove it from the store
	copyFile(t, dir, base.AddDate(0, 0, 2), "c")
	sync()
	want = []string{DefaultPrefix + "core-20261102T030000Z.db", DefaultPrefix + "core-20261103T030000Z.db", futureKey}
	if got := f.Keys(); !slices.Equal(got, want) {
		t.Fatalf("keys %v", got)
	}
}

// futureStore is signedStore with a third, signed copy dated a year ahead.
func futureStore(t *testing.T, alone bool) (Source, string) {
	t.Helper()
	d, err := db.OpenEncrypted(filepath.Join(t.TempDir(), "core.db"), tagKey)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := t.TempDir()
	times := []time.Time{time.Date(2026, 11, 3, 3, 0, 0, 0, time.UTC), time.Date(2026, 11, 4, 3, 0, 0, 0, time.UTC), time.Now().AddDate(1, 0, 0)}
	if alone {
		times = times[2:]
	}
	var last string
	for _, at := range times {
		if last, err = db.Backup(context.Background(), d, dir, tagKey, at); err != nil {
			t.Fatal(err)
		}
	}
	return DirSource{Dir: dir}, filepath.Base(last)
}

func TestARestoreWithoutANameSkipsCopiesFromTheFuture(t *testing.T) {
	src, future := futureStore(t, false)
	var warned []string
	opts := RestoreOptions{Key: tagKey, Warn: func(m string) { warned = append(warned, m) }}
	name, err := Restore(context.Background(), src, "", t.TempDir(), opts)
	if err != nil || name != newestCopy {
		t.Fatalf("%s %v", name, err)
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "1 ") || !strings.Contains(warned[0], future) || !strings.Contains(warned[0], "-name") {
		t.Fatalf("warnings: %v", warned)
	}
	// the one from the future is restorable by name
	if name, err := Restore(context.Background(), src, future, t.TempDir(), opts); err != nil || name != future {
		t.Fatalf("by name: %s %v", name, err)
	}
}

func TestARestoreWithOnlyCopiesFromTheFutureAsksForAName(t *testing.T) {
	src, future := futureStore(t, true)
	to := filepath.Join(t.TempDir(), "new")
	_, err := Restore(context.Background(), src, "", to, RestoreOptions{Key: tagKey})
	if err == nil || !strings.Contains(err.Error(), future) || !strings.Contains(err.Error(), "-name") {
		t.Fatalf("%v", err)
	}
	if name, err := Restore(context.Background(), src, future, to, RestoreOptions{Key: tagKey}); err != nil || name != future {
		t.Fatalf("by name: %s %v", name, err)
	}
}
