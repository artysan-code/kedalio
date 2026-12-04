package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kedalio/core/db"
	"kedalio/core/identity"
)

// A command can be the first to migrate after an upgrade: it takes the same copy first, beside the data.
func TestOpenDataCopiesBeforeAPendingMigration(t *testing.T) {
	dir := t.TempDir()
	started(t, testOptions(dir))
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	// the database as an older Kedalio left it: identity without its last step
	for _, q := range []string{
		"drop table if exists named_tokens",
		"alter table oauth_clients drop column scope",
		"alter table approvals drop column scope",
		"insert into schema_versions (name, version) values ('identity', 2) on conflict (name) do update set version = 2",
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	d.Close()
	d, err = openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := identity.Migrate(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	copies, err := db.Copies(filepath.Join(dir, db.FallbackCopyDirName))
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies = %v, %v; want one", copies, err)
	}
	if _, err := os.Stat(copies[0]); err != nil {
		t.Fatal(err)
	}
}
