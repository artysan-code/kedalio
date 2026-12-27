package instance

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The snapshots of a past day an older core left when it crashed are copies of the memory nobody else removes.
func TestAStartRemovesTheSnapshotsAnOlderCoreLeft(t *testing.T) {
	o := testOptions(t.TempDir())
	dir := filepath.Join(o.Data, "asof")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	write := func(name string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	const snap = "asof-0123456789abcdef.db"
	for _, n := range []string{snap, snap + "-wal", snap + "-shm", "asof-notes.txt"} {
		write(n, old)
	}
	// a young one may be a running older core's
	write("asof-fedcba9876543210.db", time.Now())
	inst, err := boot(t, o)
	if err != nil {
		t.Fatal(err)
	}
	inst.Close()
	if there(snap) || there(snap+"-wal") || there(snap+"-shm") || !there("asof-notes.txt") || !there("asof-fedcba9876543210.db") {
		entries, _ := os.ReadDir(dir)
		t.Fatal(entries)
	}
	// with nothing else in it, the folder goes too
	os.Remove(filepath.Join(dir, "asof-notes.txt"))
	write("asof-fedcba9876543210.db", old)
	if inst, err = boot(t, o); err != nil {
		t.Fatal(err)
	}
	inst.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the folder stays:", err)
	}
}
