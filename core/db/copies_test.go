package db

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two clients opened together are two processes that find the same copy due: one makes it, the other leaves it alone.
func TestOneCopyAtATime(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	d, err := OpenEncrypted(filepath.Join(dir, "core.db"), testKey(7))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Now()
	other := filepath.Join(folder, ".partial-20261224T000000Z")
	if err := os.WriteFile(other, []byte("half a copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(t.Context(), d, folder, testKey(7), now); !errors.Is(err, ErrCopying) {
		t.Fatalf("a copy was made beside another in progress: %v", err)
	}
	if err := Rotate(folder, 2, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("a copy that another process is writing was removed")
	}
	// nor one whose time is ahead of a clock set back: it says nothing of when it was written
	ahead := now.Add(24 * time.Hour)
	if err := os.Chtimes(other, ahead, ahead); err != nil {
		t.Fatal(err)
	}
	if inProgress(folder) {
		t.Error("a file dated tomorrow stops the copies until then")
	}
	// one nobody has written to for a while was left by a crash
	old := now.Add(-partialAge - time.Second)
	if err := os.Chtimes(other, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(t.Context(), d, folder, testKey(7), now); err != nil {
		t.Fatal(err)
	}
	// the same second again: the copy is there already
	if _, err := Backup(t.Context(), d, folder, testKey(7), now); !errors.Is(err, ErrCopying) {
		t.Errorf("a second copy in the same second: %v", err)
	}
	if err := Rotate(folder, 2, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("the leftover of a crash was kept")
	}
}

// Many processes that find the copy due in the same second: exactly one makes it, and it is whole.
func TestTogetherOneCopy(t *testing.T) {
	d, err := OpenEncrypted(filepath.Join(t.TempDir(), "core.db"), testKey(7))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("create table notes (body text); insert into notes values ('kept')"); err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		folder, now := t.TempDir(), time.Now().Add(time.Duration(round)*time.Second)
		errs := make(chan error, 4)
		for range cap(errs) {
			go func() { _, err := Backup(t.Context(), d, folder, testKey(7), now); errs <- err }()
		}
		made := 0
		for range cap(errs) {
			if err := <-errs; err == nil {
				made++
			} else if !errors.Is(err, ErrCopying) {
				t.Errorf("round %d: %v", round, err)
			}
		}
		if copies, _ := Copies(folder); made != 1 || len(copies) != 1 {
			t.Fatalf("round %d: %d said they made it, %d copies", round, made, len(copies))
		}
	}
}

// Copies made while the clock was ahead are neither the newest nor in the way of the good ones; with the clock set back
// the good ones are in the future, and stay.
func TestRotateCountsOnlyTheCopiesDatedUntilNow(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	name := func(at time.Time) string { return "core-" + at.Format(stampLayout) + ".db" }
	for _, c := range []struct {
		what       string
		now        time.Time
		days, left int
	}{
		{"four copies dated next year, ten daily ones since", now, 10, 4 + 5},
		{"the clock at 1970, ten good copies", time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), 10, 4 + 10},
	} {
		dir := t.TempDir()
		for i := range 4 {
			os.WriteFile(filepath.Join(dir, name(now.AddDate(1, 0, i))), nil, 0o600)
		}
		for i := range c.days {
			os.WriteFile(filepath.Join(dir, name(now.AddDate(0, 0, -i))), nil, 0o600)
		}
		if err := Rotate(dir, 5, c.now); err != nil {
			t.Fatal(err)
		}
		copies, _ := Copies(dir)
		if len(copies) != c.left {
			t.Errorf("%s: %d left, want %d", c.what, len(copies), c.left)
		}
		if _, err := os.Stat(filepath.Join(dir, name(now))); err != nil {
			t.Errorf("%s: today's copy is gone", c.what)
		}
	}
}

func TestLastCopyIgnoresADateInTheFuture(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		names []string
		want  time.Time
	}{
		{nil, time.Time{}},
		{[]string{"core-20261224T110000Z.db"}, now.Add(-time.Hour)},
		{[]string{"core-20261223T120000Z.db", "core-20270601T000000Z.db"}, now.Add(-24 * time.Hour)},
		{[]string{"core-20270601T000000Z.db"}, time.Time{}},
	} {
		dir := t.TempDir()
		for _, n := range c.names {
			if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := LastCopy(dir, now); err != nil || !got.Equal(c.want) {
			t.Errorf("%v: %v, %v; want %v", c.names, got, err, c.want)
		}
	}
}
