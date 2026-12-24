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
	if err := Rotate(folder, 2, ""); err != nil {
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
	made, err := Backup(t.Context(), d, folder, testKey(7), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := Rotate(folder, 2, made); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("the leftover of a crash was kept")
	}
}

// With the clock set back the copy just made has the oldest name: it is the one with the owner's last work.
func TestRotateNeverRemovesTheCopyJustMade(t *testing.T) {
	dir := t.TempDir()
	made := filepath.Join(dir, "core-19700101T000000Z.db")
	for _, n := range []string{"core-20261101T000000Z.db", "core-20261102T000000Z.db", filepath.Base(made)} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Rotate(dir, 2, made); err != nil {
		t.Fatal(err)
	}
	if got, _ := Copies(dir); len(got) != 2 || got[0] != made {
		t.Fatalf("copies %v", got)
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
