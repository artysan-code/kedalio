package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func preKey() []byte { return []byte(strings.Repeat("k", 32)) }

// existing makes a database the way an older version left it: migrated once, then closed.
func existing(t *testing.T, path string) {
	t.Helper()
	d, err := OpenEncrypted(path, preKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), d, "one", []string{"create table a (x)"}); err != nil {
		t.Fatal(err)
	}
	d.Close()
}

func TestCopyBeforeMigratingMakesOneVerifiedCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "core.db")
	existing(t, path)
	d, err := OpenEncrypted(path, preKey())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	bdir := filepath.Join(dir, "copies")
	var logged []string
	if err := CopyBeforeMigrating(ctx, d, bdir, preKey(), func(f string) { logged = append(logged, f) }); err != nil {
		t.Fatal(err)
	}
	// nothing pending yet: no copy
	if err := Migrate(ctx, d, "one", []string{"create table a (x)"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Copies(bdir); len(c) != 0 {
		t.Fatalf("copies with nothing pending = %v", c)
	}
	// two packages with pending steps: still one copy, made before the first step
	if err := Migrate(ctx, d, "one", []string{"create table a (x)", "create table b (x)"}); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, "two", []string{"create table c (x)"}); err != nil {
		t.Fatal(err)
	}
	copies, err := Copies(bdir)
	if err != nil || len(copies) != 1 || len(logged) != 1 {
		t.Fatalf("copies = %v (%v), logged = %v; want exactly one", copies, err, logged)
	}
	tag, err := ReadTag(copies[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyCopy(copies[0], filepath.Base(copies[0]), tag, preKey()); err != nil {
		t.Fatalf("VerifyCopy: %v", err)
	}
	// the copy holds the database as it was: table a, no table b
	c, err := OpenEncrypted(copies[0], preKey())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var n int
	if err := c.QueryRow("select count(*) from sqlite_master where name = 'b'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("the copy has table b (%d, %v): it was made after the step", n, err)
	}
	if err := d.QueryRow("select count(*) from sqlite_master where name = 'b'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("the migration did not apply (%d, %v)", n, err)
	}
}

func TestCopyBeforeMigratingSkipsAFreshDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := OpenEncrypted(filepath.Join(dir, "core.db"), preKey())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	bdir := filepath.Join(dir, "copies")
	if err := CopyBeforeMigrating(ctx, d, bdir, preKey(), nil); err != nil {
		t.Fatal(err)
	}
	// the first package leaves a version behind; the second must not take that for an existing database
	if err := Migrate(ctx, d, "one", []string{"create table a (x)"}); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, "two", []string{"create table b (x)"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Copies(bdir); len(c) != 0 {
		t.Fatalf("a fresh database got copies: %v", c)
	}
}

func TestCopyBeforeMigratingFailureStopsTheMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "core.db")
	existing(t, path)
	d, err := OpenEncrypted(path, preKey())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	// a file where the folder should be: the copy cannot be made
	bdir := filepath.Join(dir, "copies")
	if err := os.WriteFile(bdir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CopyBeforeMigrating(ctx, d, bdir, preKey(), nil); err != nil {
		t.Fatal(err)
	}
	err = Migrate(ctx, d, "one", []string{"create table a (x)", "create table b (x)"})
	if err == nil || !strings.Contains(err.Error(), "before the migration") {
		t.Fatalf("Migrate = %v; want the copy's failure", err)
	}
	var n int
	if err := d.QueryRow("select count(*) from sqlite_master where name = 'b'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("the step ran although the copy failed (%d, %v)", n, err)
	}
}

// Two processes at the same upgrade: the second waits for the first one's copy, then makes its own and goes on.
func TestAnUpgradeWaitsForAnotherProcessesCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "core.db")
	existing(t, path)
	d, err := OpenEncrypted(path, preKey())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	bdir := filepath.Join(dir, "copies")
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(bdir, partialPrefix+"other")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ArmCopyBeforeMigrating(t.Context(), d, dir, bdir, preKey(), nil); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(250*time.Millisecond, func() { os.Remove(other) })
	if err := Migrate(t.Context(), d, "one", []string{"create table a (x)", "create table b (x)"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Copies(bdir); len(c) != 1 {
		t.Fatalf("copies %v", c)
	}
}
