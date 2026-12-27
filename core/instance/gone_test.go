package instance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/vault"
)

// boot starts an instance that is stopped at the end of the test.
func boot(t *testing.T, o Options) (*Instance, error) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	inst, err := o.Start(ctx)
	t.Cleanup(func() {
		stop()
		if inst != nil {
			inst.Close()
		}
	})
	return inst, err
}

func refuses(t *testing.T, o Options, says ...string) {
	t.Helper()
	_, err := boot(t, o)
	if err == nil {
		t.Fatal("it started an empty memory")
	}
	for _, s := range says {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("the message does not say %q: %v", s, err)
		}
	}
	if _, err := os.Stat(filepath.Join(o.Data, "core.db")); !os.IsNotExist(err) {
		t.Errorf("core.db was made: %v", err)
	}
}

// lost is a data folder whose database is gone, with one copy of it left in dir.
func lost(t *testing.T, dir string) (Options, string) {
	t.Helper()
	o := testOptions(t.TempDir())
	started(t, o)
	raw, _ := vault.HostKey(o.Data, false)
	key, _ := vault.DatabaseKey(raw)
	d, err := db.OpenEncrypted(filepath.Join(o.Data, "core.db"), key)
	if err != nil {
		t.Fatal(err)
	}
	if dir == "" {
		dir = t.TempDir()
	} else {
		dir = filepath.Join(o.Data, dir)
	}
	copied, err := db.Backup(context.Background(), d, dir, key, at)
	d.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"core.db", "core.db-wal", "core.db-shm"} {
		os.Remove(filepath.Join(o.Data, f))
	}
	return o, copied
}

var at = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func TestAMemoryThatIsGoneDoesNotStartEmpty(t *testing.T) {
	for name, c := range map[string]struct{ in, backupDir string }{
		"the folder of -backup-dir":           {"", "same"},
		"the daily copies of a local install": {OwnBackupsDir, "same"},
		"local copies, -backup-dir now none":  {OwnBackupsDir, ""},
		"local copies, -backup-dir now moved": {OwnBackupsDir, "other"},
		"the copy taken before a migration":   {"before-migration", ""},
	} {
		t.Run(name, func(t *testing.T) {
			o, copied := lost(t, c.in)
			switch c.backupDir {
			case "same":
				o.BackupDir = filepath.Dir(copied)
			case "other":
				o.BackupDir = t.TempDir()
			}
			refuses(t, o, filepath.Dir(copied), filepath.Base(copied), "kek")
			if _, err := os.Stat(copied); err != nil {
				t.Errorf("the copy is gone: %v", err)
			}
		})
	}
}

// A copy dated in the future was made while the clock was wrong: following the message would bring old work back.
func TestTheCopyToGoBackToIsNotOneFromTheFuture(t *testing.T) {
	o, copied := lost(t, OwnBackupsDir)
	for _, name := range []string{"core-20200101T000000Z.db", "core-21000101T000000Z.db"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(copied), name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refuses(t, o, "The newest copy is "+copied+".")
}

// The message says to copy the newest copy back: doing just that brings the memory back.
func TestACopyPutBackByHandStarts(t *testing.T) {
	o, copied := lost(t, OwnBackupsDir)
	b, err := os.ReadFile(copied)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(o.Data, "core.db"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	inst, err := boot(t, o)
	if err != nil {
		t.Fatal(err)
	}
	readMarker(t, inst)
}

// A log left by the database is a sign too, even with no copy anywhere.
func TestALeftoverLogDoesNotStartEmpty(t *testing.T) {
	for _, rest := range []string{"core.db-wal", "core.db-journal"} {
		o := testOptions(t.TempDir())
		if err := os.WriteFile(filepath.Join(o.Data, rest), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		refuses(t, o, rest)
	}
}

// A first install starts: an empty folder, a key supplied beforehand, an empty backups folder with someone's own file.
func TestAFirstInstallStillStarts(t *testing.T) {
	supplied := testOptions(t.TempDir())
	if _, err := vault.HostKey(supplied.Data, true); err != nil {
		t.Fatal(err)
	}
	other := testOptions(t.TempDir())
	other.BackupDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(other.BackupDir, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, o := range map[string]Options{"empty folder": testOptions(filepath.Join(t.TempDir(), "new")), "key beforehand": supplied, "backup folder with other files": other} {
		if name == "empty folder" {
			os.MkdirAll(o.Data, 0o700)
		}
		if _, err := boot(t, o); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// Two clients opened together on a new folder: the second may see no core.db, then the first one's log beside it.
func TestADatabaseBeingMadeByAnotherProcessIsNotGone(t *testing.T) {
	o := testOptions(t.TempDir())
	for _, name := range []string{"core.db", "core.db-wal"} {
		if err := os.WriteFile(filepath.Join(o.Data, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.gone(); err != nil {
		t.Fatal(err)
	}
}

// A copy a little ahead may be the newest one under a clock that is wrong: the message names it too.
func TestACopyALittleAheadIsNamedBesideTheOneToGoBackTo(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, OwnBackupsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stamp := func(at time.Time) string { return "core-" + at.UTC().Format("20060102T150405Z") + ".db" }
	old, ahead := stamp(time.Now().Add(-24*time.Hour)), stamp(time.Now().Add(3*time.Hour))
	for _, n := range []string{old, ahead} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := Options{Data: data}.gone()
	if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), ahead) || !strings.Contains(err.Error(), "clock") {
		t.Fatal(err)
	}
}
