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

// aheadStore is a store with a signed copy of an old day and one dated `ahead` of this computer's clock.
func aheadStore(t *testing.T, ahead time.Duration) (src Source, old, last string) {
	t.Helper()
	d, err := db.OpenEncrypted(filepath.Join(t.TempDir(), "core.db"), tagKey)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := t.TempDir()
	for i, at := range []time.Time{time.Now().Add(-24 * time.Hour), time.Now().Add(ahead)} {
		p, err := db.Backup(context.Background(), d, dir, tagKey, at)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			old = filepath.Base(p)
		}
		last = filepath.Base(p)
	}
	return DirSource{Dir: dir}, old, last
}

// A newest copy a little ahead of this computer's clock is most likely good and the clock wrong: nothing is chosen.
func TestARestoreAsksWhenTheNewestCopyIsAheadOfThisClock(t *testing.T) {
	for _, ahead := range []time.Duration{11 * time.Minute, 3 * time.Hour, 47 * time.Hour} {
		src, old, last := aheadStore(t, ahead)
		to := filepath.Join(t.TempDir(), "new")
		opts := RestoreOptions{Key: tagKey}
		_, err := Restore(context.Background(), src, "", to, opts)
		if err == nil {
			t.Fatalf("%v ahead: one was chosen", ahead)
		}
		for _, want := range []string{last, old, "clock", "-name"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%v ahead: no %q in %v", ahead, want, err)
			}
		}
		// the one a little ahead still makes the older one a rollback
		if _, err := Restore(context.Background(), src, old, to, opts); err == nil || !strings.Contains(err.Error(), "-allow-older") {
			t.Fatalf("%v ahead: rollback %v", ahead, err)
		}
		if name, err := Restore(context.Background(), src, last, to, opts); err != nil || name != last {
			t.Fatalf("%v ahead: by name %s %v", ahead, name, err)
		}
	}
	src, _, last := aheadStore(t, 90*time.Second) // two clocks that differ a little: it is simply the newest
	if name, err := Restore(context.Background(), src, "", t.TempDir(), RestoreOptions{Key: tagKey}); err != nil || name != last {
		t.Fatalf("90 s ahead: %s %v", name, err)
	}
	src, old, _ := aheadStore(t, 49*time.Hour)
	if name, err := Restore(context.Background(), src, "", t.TempDir(), RestoreOptions{Key: tagKey}); err != nil || name != old {
		t.Fatalf("49 h ahead: %s %v", name, err)
	}
}

// A copy a few minutes ahead (two clocks that differ a little) is counted as any other: rotated, newest, sent once.
func TestACopyAFewMinutesAheadIsCounted(t *testing.T) {
	f := fakes3.New(t)
	u := &Uploader{Client: clientFor(f), Keep: 1}
	dir := t.TempDir()
	ahead := time.Now().Add(5 * time.Minute).UTC().Truncate(time.Second)
	copyFile(t, dir, ahead.Add(-24*time.Hour), "a")
	copyFile(t, dir, ahead, "b")
	if _, err := u.Sync(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	want := []string{DefaultPrefix + "core-" + ahead.Format("20060102T150405Z") + ".db"}
	if got := f.Keys(); !slices.Equal(got, want) {
		t.Fatalf("keys %v", got)
	}
	if got := u.State().NewestCopy; !got.Equal(ahead) {
		t.Fatalf("newest %v", got)
	}
}
