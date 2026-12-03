package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
	"kedalio/core/mirror"
	"kedalio/core/projects"
	"kedalio/core/tasks"
)

// seedInstance makes a started instance with a note, a task and project data, and returns its folder.
func seedInstance(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	started(t, testOptions(dir))
	ctx := context.Background()
	d, err := openData(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	store := memory.New(d, nil)
	if _, err := store.Write(ctx, "notes/alpha.md", "# Alpha\n\nThe first note.\n", "alice"); err != nil {
		t.Fatal(err)
	}
	book := tasks.NewBook(store, d, "owner", time.UTC, "owner")
	if _, err := book.Add(ctx, tasks.Input{Title: "Write the import"}); err != nil {
		t.Fatal(err)
	}
	ps := projects.New(d)
	if err := ps.AddPlace(ctx, "work/site", "folder", "/home/alice/site", ""); err != nil {
		t.Fatal(err)
	}
	if err := ps.AddPlace(ctx, "work/site", "repo", "example.com/alice/site", "main"); err != nil {
		t.Fatal(err)
	}
	if err := ps.SetSetting(ctx, "work/site", "lang", json.RawMessage(`"go"`)); err != nil {
		t.Fatal(err)
	}
	if err := ps.Ignore(ctx, "/home/alice/scratch"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func exportTo(t *testing.T, data string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "copy")
	if err := runExport(context.Background(), []string{"-data", data, "-out", out}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	return out
}

// hand makes an export folder from page texts, as a person with an editor could.
func hand(t *testing.T, pages map[string]string, language string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "copy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := mirror.Manifest{KedalioVersion: "test", Language: language, Created: time.Now()}
	pj, _ := json.Marshal(mirror.Projects{FormatVersion: mirror.FormatVersion, Projects: []mirror.Project{}})
	files := map[string]string{mirror.ProjectsName: string(pj)}
	for p, b := range pages {
		files[p] = b
	}
	for p, b := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		m.Files = append(m.Files, mirror.HashBytes(p, []byte(b)))
	}
	if err := mirror.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readAll(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		got[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func pageBody(t *testing.T, data, page string) *string {
	t.Helper()
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	doc, err := memory.New(d, nil).Get(context.Background(), page)
	if err != nil {
		t.Fatal(err)
	}
	if doc == nil {
		return nil
	}
	return &doc.Body
}

func TestImportRoundTripGivesAnExportByteIdenticalToTheFirst(t *testing.T) {
	src := seedInstance(t)
	first := exportTo(t, src)

	dst := t.TempDir()
	started(t, testOptions(dst))
	var out bytes.Buffer
	if err := runImport(context.Background(), []string{"-data", dst, first}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	second := exportTo(t, dst)

	a, b := readAll(t, first), readAll(t, second)
	var ma, mb mirror.Manifest
	if err := json.Unmarshal([]byte(a[mirror.ManifestName]), &ma); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(b[mirror.ManifestName]), &mb); err != nil {
		t.Fatal(err)
	}
	// the manifest names the moment it was made; everything else must be the same bytes
	delete(a, mirror.ManifestName)
	delete(b, mirror.ManifestName)
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("files: %d then %d", len(a), len(b))
	}
	for p, want := range a {
		if b[p] != want {
			t.Errorf("%s differs after the round trip:\n%q\n%q", p, want, b[p])
		}
	}
	if ma.Language != mb.Language || len(ma.Files) != len(mb.Files) {
		t.Errorf("manifests differ: %+v / %+v", ma, mb)
	}
	var tasksSeen int
	for p := range a {
		if strings.HasPrefix(p, "tasks/") {
			tasksSeen++
		}
	}
	if tasksSeen == 0 || !strings.Contains(a[mirror.ProjectsName], "example.com/alice/site") {
		t.Fatalf("the seed lacks a task or a project: %v", a)
	}
}

func TestImportTakesTheLanguageFromTheManifest(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	dir := hand(t, map[string]string{"notes/uno.md": "# Uno\n\nUna nota.\n"}, "Italian")
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	d, err := openData(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var lang string
	if err := d.QueryRow("select v from memory_meta where k = 'language'").Scan(&lang); err != nil || lang != "Italian" {
		t.Fatalf("language %q, %v", lang, err)
	}
}

func TestImportRefusesWhatMemoryWriteRefusesAndWritesNothing(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	dir := hand(t, map[string]string{
		"notes/fine.md":   "# Fine\n\nA harmless note.\n",
		"notes/secret.md": "# Secret\n\nThe login.\n\npassword = hunter2hunter2\n",
	}, "English")
	var out bytes.Buffer
	err := runImport(context.Background(), []string{"-data", dst, dir}, &out)
	if err == nil || !strings.Contains(out.String(), "refused notes/secret.md") || !strings.Contains(out.String(), "credential") {
		t.Fatalf("err %v, output:\n%s", err, out.String())
	}
	if pageBody(t, dst, "notes/fine.md") != nil || pageBody(t, dst, "notes/secret.md") != nil {
		t.Fatal("a refused import wrote a page")
	}
}

func TestImportSkipsAPageThatExistsReportsItAndFailsAtTheEnd(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	d, err := openData(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memory.New(d, nil).Write(context.Background(), "notes/alpha.md", "# Alpha\n\nMine, edited here.\n", "alice"); err != nil {
		t.Fatal(err)
	}
	d.Close()
	dir := hand(t, map[string]string{
		"notes/alpha.md": "# Alpha\n\nFrom the export.\n",
		"notes/beta.md":  "# Beta\n\nA new note.\n",
	}, "English")
	var out bytes.Buffer
	err = runImport(context.Background(), []string{"-data", dst, dir}, &out)
	if !errors.Is(err, errImportIncomplete) || !strings.Contains(out.String(), "skipped notes/alpha.md") {
		t.Fatalf("err %v, output:\n%s", err, out.String())
	}
	if b := pageBody(t, dst, "notes/alpha.md"); b == nil || !strings.Contains(*b, "edited here") {
		t.Fatalf("the existing page was replaced: %v", b)
	}
	if pageBody(t, dst, "notes/beta.md") == nil {
		t.Fatal("the other page was not imported")
	}
	// the same folder again: beta is there as it was, alpha is still skipped
	out.Reset()
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &out); !errors.Is(err, errImportIncomplete) {
		t.Fatalf("second run: %v", err)
	}
}

func TestImportRefusesATamperedOrUnknownFolderBeforeTouchingTheDatabase(t *testing.T) {
	src := seedInstance(t)
	dst := t.TempDir()
	started(t, testOptions(dst))

	tampered := exportTo(t, src)
	if err := os.WriteFile(filepath.Join(tampered, "notes", "alpha.md"), []byte("# Alpha\n\nChanged.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runImport(context.Background(), []string{"-data", dst, tampered}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("tampered: %v", err)
	}

	extra := exportTo(t, src)
	if err := os.WriteFile(filepath.Join(extra, "notes", "planted.md"), []byte("# Planted\n\nNot listed.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runImport(context.Background(), []string{"-data", dst, extra}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not in the manifest") {
		t.Fatalf("extra file: %v", err)
	}

	newer := exportTo(t, src)
	mp := filepath.Join(newer, mirror.ManifestName)
	b, _ := os.ReadFile(mp)
	if err := os.WriteFile(mp, bytes.Replace(b, []byte(`"format_version": 1`), []byte(`"format_version": 99`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runImport(context.Background(), []string{"-data", dst, newer}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "format version") {
		t.Fatalf("unknown format: %v", err)
	}
	if pageBody(t, dst, "notes/alpha.md") != nil {
		t.Fatal("a refused folder wrote a page")
	}
}

func TestImportRefusesWhileTheCoreRunsOnTheSameData(t *testing.T) {
	dst := t.TempDir()
	o := testOptions(dst)
	started(t, o)
	ctx, stop := context.WithCancel(context.Background())
	inst, err := o.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		inst.Close()
	}()
	dir := hand(t, map[string]string{"notes/beta.md": "# Beta\n\nA new note.\n"}, "English")
	err = runImport(ctx, []string{"-data", dst, dir}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("while the core runs: %v", err)
	}
}

func TestImportUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"a", "b"}} {
		if err := runImport(context.Background(), args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%v: %v", args, err)
		}
	}
}
