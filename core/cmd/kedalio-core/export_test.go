package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kedalio/core/memory"
	"kedalio/core/mirror"
)

func TestExportWritesAVerifiableFolderFromAnInstanceDatabase(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memory.New(d, nil).Write(context.Background(), "notes/alpha.md", "# Alpha\n", "alice"); err != nil {
		t.Fatal(err)
	}
	d.Close()

	out := filepath.Join(t.TempDir(), "copy")
	var buf bytes.Buffer
	if err := runExport(context.Background(), []string{"-data", dir, "-out", out}, &buf); err != nil {
		t.Fatal(err)
	}
	m, err := mirror.ReadManifest(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := mirror.VerifyDir(out, m); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "notes", "alpha.md")); err != nil {
		t.Fatal(err)
	}
	// a second export into the same folder is refused
	if err := runExport(context.Background(), []string{"-data", dir, "-out", out}, &buf); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("second export: %v", err)
	}
	if err := runExport(context.Background(), []string{"-data", dir}, &buf); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("no -out: %v", err)
	}
}
