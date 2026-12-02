package offsite

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
)

// backupDir makes two real, tagged copies with db.Backup, as the core does into -backup-dir.
func backupDir(t *testing.T) string {
	t.Helper()
	d, err := db.OpenEncrypted(filepath.Join(t.TempDir(), "core.db"), tagKey)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.Exec("create table notes (body text)")
	dir := t.TempDir()
	for day := 3; day <= 4; day++ {
		if _, err := db.Backup(context.Background(), d, dir, tagKey, time.Date(2026, 11, day, 3, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestACopyMadeByBackupRestoresFromAFolder(t *testing.T) {
	dir := backupDir(t)
	to := t.TempDir()
	name, err := Restore(context.Background(), DirSource{dir}, "", to, RestoreOptions{Key: tagKey})
	if err != nil || name != newestCopy {
		t.Fatalf("%s %v", name, err)
	}
	got, _ := os.ReadFile(filepath.Join(to, "core.db"))
	want, _ := os.ReadFile(filepath.Join(dir, newestCopy))
	if !bytes.Equal(got, want) {
		t.Fatal("the restored file is not the copy")
	}
}

func TestAFolderRestoreRefusesATamperedByte(t *testing.T) {
	dir := backupDir(t)
	flipByte(t, filepath.Join(dir, newestCopy))
	to := t.TempDir()
	_, err := Restore(context.Background(), DirSource{dir}, "", to, RestoreOptions{Key: tagKey, AllowUnsigned: true, AllowOlder: true})
	if !errors.Is(err, db.ErrTagInvalid) {
		t.Fatalf("a flipped copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "core.db")); err == nil {
		t.Fatal("a refused copy was kept")
	}
}

func TestAFolderRestoreRefusesAMissingTagUnlessAllowed(t *testing.T) {
	dir := backupDir(t)
	os.Remove(filepath.Join(dir, newestCopy+".tag"))
	_, err := Restore(context.Background(), DirSource{dir}, newestCopy, t.TempDir(), RestoreOptions{Key: tagKey})
	if err == nil || !strings.Contains(err.Error(), "-allow-unsigned") {
		t.Fatalf("a missing tag: %v", err)
	}
	if _, err := Restore(context.Background(), DirSource{dir}, newestCopy, t.TempDir(), unsignedOK); err != nil {
		t.Fatal(err)
	}
}

func TestAFolderRestoreRefusesACopyOlderThanTheNewestTaggedOne(t *testing.T) {
	dir := backupDir(t)
	_, err := Restore(context.Background(), DirSource{dir}, olderCopy, t.TempDir(), RestoreOptions{Key: tagKey})
	if err == nil || !strings.Contains(err.Error(), "-allow-older") {
		t.Fatalf("an older copy: %v", err)
	}
	if _, err := Restore(context.Background(), DirSource{dir}, olderCopy, t.TempDir(), RestoreOptions{Key: tagKey, AllowOlder: true}); err != nil {
		t.Fatal(err)
	}
}

func TestDirSourceRefusesANameThatLeavesTheFolder(t *testing.T) {
	_, err := DirSource{t.TempDir()}.Get(context.Background(), "../core.db", &bytes.Buffer{})
	if err == nil {
		t.Fatal("a path was read")
	}
}

func TestDirSourceStopsAtTheListedSize(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x"), []byte("12345"), 0o600)
	var b bytes.Buffer
	if _, err := (DirSource{dir}).GetUpTo(context.Background(), "x", &b, 4); err == nil {
		t.Fatal("a longer file was read whole")
	}
}

func TestARestoreDoesNotWriteThroughAPlantedPartialSymlink(t *testing.T) {
	dir := backupDir(t)
	to := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("keep"), 0o600)
	if err := os.Symlink(victim, filepath.Join(to, "core.db.partial")); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), DirSource{dir}, "", to, RestoreOptions{Key: tagKey}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Fatalf("the restore wrote through the link: %q", b)
	}
}
