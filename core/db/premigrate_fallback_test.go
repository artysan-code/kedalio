package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArmCopyFallbackRotatesAndCleansPartials(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "core.db")
	existing(t, path)
	cdir := filepath.Join(dir, FallbackCopyDirName)
	if err := os.MkdirAll(cdir, 0o700); err != nil {
		t.Fatal(err)
	}
	// older copies, and the leftover of a killed copy
	for _, n := range []string{"core-20200101T000000Z.db", "core-20200102T000000Z.db", "core-20200103T000000Z.db"} {
		if err := os.WriteFile(filepath.Join(cdir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cdir, ".partial-x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-partialAge - time.Second)
	if err := os.Chtimes(filepath.Join(cdir, ".partial-x"), old, old); err != nil {
		t.Fatal(err)
	}
	d, err := OpenEncrypted(path, preKey())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := ArmCopyBeforeMigrating(ctx, d, dir, "", preKey(), nil); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, "one", []string{"create table a (x)", "create table b (x)"}); err != nil {
		t.Fatal(err)
	}
	copies, _ := Copies(cdir)
	if len(copies) != FallbackKeep {
		t.Fatalf("copies = %v; want the newest %d", copies, FallbackKeep)
	}
	if _, err := os.Stat(filepath.Join(cdir, ".partial-x")); err == nil {
		t.Error("the partial was kept")
	}
	if _, ok := guards.Load(d); ok {
		t.Error("the guard outlives its copy")
	}
}

func TestCopyErrorNamesTheFolderAndTheWayOut(t *testing.T) {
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
	if err := os.WriteFile(bdir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ArmCopyBeforeMigrating(ctx, d, dir, bdir, preKey(), nil); err != nil {
		t.Fatal(err)
	}
	err = Migrate(ctx, d, "one", []string{"create table a (x)", "create table b (x)"})
	if err == nil || !strings.Contains(err.Error(), bdir) || !strings.Contains(err.Error(), "unset the backup folder") {
		t.Fatalf("error = %v; want the folder and what to do", err)
	}
}
