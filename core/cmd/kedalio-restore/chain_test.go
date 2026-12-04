package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/instance"
	"kedalio/core/memory"
	"kedalio/core/memory/docs"
	"kedalio/core/memory/search"
	"kedalio/core/offsite"
	"kedalio/core/offsite/fakes3"
	"kedalio/core/tasks"
	"kedalio/core/vault"
)

const (
	pageBody = "# Okapi notes\n\nThe okapi page survives the restore.\n"
	taskName = "Feed the okapi"
	docText  = "# Okapi manual\n\nHow to keep an okapi.\n"
	docHash  = "9f62daea369af91e9c077cd4f8619476cf19ae1d12c708ce622752b9a7207dc3"
)

// lostServer builds what the owner has when the server is gone: a core that wrote a page, a task and a collection
// document, backed up the way the running core does (db.Backup into the folder, then offsite.Uploader.Sync to the
// store). It gives the recovery code, the local backup folder and the store.
func lostServer(t *testing.T) (code, backups string, store *fakes3.Store) {
	t.Helper()
	ctx := context.Background()
	o := instance.Options{Data: t.TempDir(), Token: "t", Language: "English"}
	inst, err := o.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := search.New(ctx, inst.DB)
	if err != nil {
		t.Fatal(err)
	}
	store1 := memory.New(inst.DB, ix)
	if _, err := store1.Write(ctx, "notes/okapi.md", pageBody, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.NewBook(store1, inst.DB, "owner", time.UTC, "owner").Add(ctx, tasks.Input{Title: taskName}); err != nil {
		t.Fatal(err)
	}
	cols := &memory.Collections{Store: store1, Index: ix, Fetch: &docs.Fetcher{},
		Slug: func(p string) string { return strings.ToLower(strings.ReplaceAll(p, " ", "-")) + ".md" }}
	col, err := cols.Save(ctx, "alice", memory.CollectionInput{Name: "Manuals"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cols.AddDocument(ctx, "alice", col.ID, docs.Source{File: &docs.File{Name: "okapi.md", Bytes: []byte(docText)}}); err != nil {
		t.Fatal(err)
	}

	raw, err := vault.HostKey(o.Data, false)
	if err != nil || raw == nil {
		t.Fatalf("no key file: %v", err)
	}
	dbKey, err := vault.DatabaseKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	backups = t.TempDir()
	if _, err := db.Backup(ctx, inst.DB, backups, dbKey, time.Now()); err != nil {
		t.Fatal(err)
	}
	store = fakes3.New(t)
	up := &offsite.Uploader{Keep: 3, Client: &offsite.Client{
		Endpoint: store.URL, Bucket: fakes3.Bucket, Region: fakes3.Region, Prefix: offsite.DefaultPrefix,
		Credentials: func(context.Context) (string, string, error) { return fakes3.Access, fakes3.Secret, nil },
	}}
	if n, err := up.Sync(ctx, backups); err != nil || n == 0 {
		t.Fatalf("upload: %d %v", n, err)
	}
	if err := inst.Close(); err != nil {
		t.Fatal(err)
	}
	return vault.RecoveryCode(raw), backups, store
}

// storeArgs and the environment are what the owner types on the new machine.
func storeArgs(t *testing.T, store *fakes3.Store, code string) []string {
	t.Helper()
	t.Setenv("BACKUP_S3_ACCESS_KEY", fakes3.Access)
	t.Setenv("BACKUP_S3_SECRET_KEY", fakes3.Secret)
	t.Setenv("KEDALIO_RECOVERY_CODE", code)
	return []string{"-endpoint", store.URL, "-bucket", fakes3.Bucket, "-region", fakes3.Region}
}

// reopen starts the core on the restored folder as it would: locked first, then the recovery code, then the data.
func reopen(t *testing.T, folder, code string) {
	t.Helper()
	ctx := context.Background()
	o := instance.Options{Data: folder, Token: "t", Language: "English"}
	if _, err := o.Start(ctx); !errors.Is(err, instance.ErrLocked) {
		t.Fatalf("a restored folder without its key file should come up locked: %v", err)
	}
	inst, err := o.Unlock(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()

	ix, err := search.New(ctx, inst.DB)
	if err != nil {
		t.Fatal(err)
	}
	store := memory.New(inst.DB, ix)
	page, err := store.Get(ctx, "notes/okapi.md")
	if err != nil || page == nil || !strings.Contains(page.Body, pageBody) {
		t.Fatalf("page: %+v %v", page, err)
	}
	all, err := tasks.NewBook(store, inst.DB, "owner", time.UTC, "owner").List(ctx)
	if err != nil || len(all) != 1 || all[0].Title != taskName {
		t.Fatalf("tasks: %+v %v", all, err)
	}
	cols := &memory.Collections{Store: store, Index: ix, Fetch: &docs.Fetcher{}}
	list, err := ix.Collections(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Manuals" {
		t.Fatalf("collections: %+v %v", list, err)
	}
	got, err := cols.Documents(ctx, list[0].ID)
	// the hash covers the content as it was added, so a changed byte shows
	if err != nil || len(got) != 1 || got[0].Origin != "okapi.md" || got[0].Chunks != 1 || got[0].Hash != docHash {
		t.Fatalf("documents: %+v %v", got, err)
	}
}

func TestABackupRestoresFromTheStoreAndFromTheFolderIntoACoreWithTheSameData(t *testing.T) {
	code, backups, store := lostServer(t)

	fromStore := t.TempDir()
	if err := run(append(storeArgs(t, store, code), "-to", fromStore)); err != nil {
		t.Fatal(err)
	}
	reopen(t, fromStore, code)

	fromFolder := t.TempDir()
	if err := run([]string{"-from", backups, "-to", fromFolder}); err != nil {
		t.Fatal(err)
	}
	reopen(t, fromFolder, code)
}

func TestARefusedRestoreLeavesTheNewFolderEmpty(t *testing.T) {
	code, backups, store := lostServer(t)
	args := storeArgs(t, store, code)

	// another instance's recovery code: well formed, but it signs nothing here
	other := vault.RecoveryCode(make([]byte, 32))
	t.Setenv("KEDALIO_RECOVERY_CODE", other)
	wrong := t.TempDir()
	err := run(append(args, "-to", wrong))
	if err == nil || !errors.Is(err, db.ErrTagInvalid) {
		t.Fatalf("a wrong recovery code: %v", err)
	}
	assertEmpty(t, wrong)

	// a copy changed after it was signed
	t.Setenv("KEDALIO_RECOVERY_CODE", code)
	copies, err := db.Copies(backups)
	if err != nil || len(copies) != 1 {
		t.Fatalf("%v %v", copies, err)
	}
	b, err := os.ReadFile(copies[0])
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 1
	if err := os.WriteFile(copies[0], b, 0o600); err != nil {
		t.Fatal(err)
	}
	tampered := t.TempDir()
	err = run([]string{"-from", backups, "-to", tampered})
	if err == nil || !errors.Is(err, db.ErrTagInvalid) {
		t.Fatalf("a tampered copy: %v", err)
	}
	assertEmpty(t, tampered)
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, "*"))
	hidden, _ := filepath.Glob(filepath.Join(dir, ".*"))
	if err != nil || len(left)+len(hidden) != 0 {
		t.Fatalf("%s is not empty after a refused restore: %v %v", dir, left, hidden)
	}
}
