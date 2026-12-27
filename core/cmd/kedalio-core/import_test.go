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
	if err := ps.AddPlace(ctx, "work/site", "repo", "https://example.com/alice/site", "main"); err != nil {
		t.Fatal(err)
	}
	if err := ps.SetSetting(ctx, "work/site", "session", json.RawMessage(`{"mode":"work"}`)); err != nil {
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
	return handWith(t, pages, language, mirror.Projects{FormatVersion: mirror.ProjectsFormatVersion, Projects: []mirror.Project{}})
}

// handWith is hand with the content of projects.json given.
func handWith(t *testing.T, pages map[string]string, language string, projectsFile mirror.Projects) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "copy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := mirror.Manifest{KedalioVersion: "test", Language: language, Created: time.Now()}
	pj, _ := json.Marshal(projectsFile)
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

// A secret in one page does not keep the rest of a memory out: that page is left out and named, the secret is not shown,
// and the exit code says that something is missing.
func TestImportLeavesOutWhatHoldsASecretAndBringsTheRest(t *testing.T) {
	const word, key = "hunter2hunter2", "ghp_" + "0123456789abcdefghijABCDEFGHIJ012345"
	dst := t.TempDir()
	started(t, testOptions(dst))
	dir := handWith(t, map[string]string{
		"notes/fine.md":        "# Fine\n\nA harmless note.\n",
		"notes/router.md":      "# Router\n\nThe login.\n\npassword = " + word + "\n",
		"notes/alarm.md":       "# Alarm\n\nThe alarm code is 4471.\n",
		"notes/" + key + ".md": "# A name\n\nNothing to hide in the text.\n",
		// its title repeats the secret: nothing of it can be told
		"notes/" + key + "Z.md": "# Key " + key + "Z\n\nText.\n",
	}, "English", mirror.Projects{FormatVersion: mirror.ProjectsFormatVersion, Projects: []mirror.Project{
		{Path: "work/site", Places: []mirror.Place{{Kind: "folder", Value: "/home/alice/site"}}, Settings: map[string]json.RawMessage{
			"session": json.RawMessage(`{"start":["export password = ` + word + `"]}`)}},
	}, Ignored: []string{"/home/alice/scratch"}})
	var out bytes.Buffer
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &out); !errors.Is(err, errImportIncomplete) {
		t.Fatalf("err %v, output:\n%s", err, out.String())
	}
	got := out.String()
	for _, want := range []string{"left out notes/router.md", "left out notes/alarm.md", "left out a page under notes/ titled «A name»", "left out a page under notes/:", "left out setting session of work/site", "5 left out"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not said:\n%s", want, got)
		}
	}
	for _, secret := range []string{word, key, "4471"} {
		if strings.Contains(got, secret) {
			t.Errorf("the secret is shown:\n%s", got)
		}
	}
	if pageBody(t, dst, "notes/fine.md") == nil || pageBody(t, dst, "notes/router.md") != nil || pageBody(t, dst, "notes/alarm.md") != nil || pageBody(t, dst, "notes/"+key+".md") != nil {
		t.Error("not the page without a secret and that one alone")
	}
	if n := countRows(t, dst, "select count(*) from project_places"); n != 1 {
		t.Errorf("%d places, want the one of work/site", n)
	}
	if n := countRows(t, dst, "select count(*) from project_settings"); n != 0 {
		t.Errorf("%d settings, want none", n)
	}
}

func TestImportRefusesWhatMemoryWriteRefusesAndWritesNothing(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	dir := hand(t, map[string]string{
		"notes/fine.md":     "# Fine\n\nA harmless note.\n",
		"notes/untitled.md": "No title here.\n",
	}, "English")
	var out bytes.Buffer
	err := runImport(context.Background(), []string{"-data", dst, dir}, &out)
	if err == nil || !strings.Contains(out.String(), "refused notes/untitled.md") {
		t.Fatalf("err %v, output:\n%s", err, out.String())
	}
	if pageBody(t, dst, "notes/fine.md") != nil || pageBody(t, dst, "notes/untitled.md") != nil {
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
	if err := os.WriteFile(mp, bytes.Replace(b, []byte(`"format_version": 2`), []byte(`"format_version": 99`), 1), 0o600); err != nil {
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

// refusedImport runs an import that must be refused and returns what it printed; nothing may have been written.
func refusedImport(t *testing.T, dst, dir string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &out); err == nil {
		t.Fatalf("import was not refused:\n%s", out.String())
	}
	return out.String()
}

func countRows(t *testing.T, data, query string) int {
	t.Helper()
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImportRefusesProjectsTheToolsWouldRefuseAndWritesNothing(t *testing.T) {
	good := mirror.Project{Path: "work/site", Places: []mirror.Place{{Kind: "folder", Value: "/home/alice/site"}}}
	cases := map[string]mirror.Project{
		"project path": {Path: "../../Etc Passwd"},
		"repo http":    {Path: "work/a", Places: []mirror.Place{{Kind: "repo", Value: "http://example.com/alice/a"}}},
		"repo junk":    {Path: "work/a", Places: []mirror.Place{{Kind: "repo", Value: "not a repo"}}},
		"branch":       {Path: "work/a", Places: []mirror.Place{{Kind: "repo", Value: "https://example.com/alice/a", Branch: "x; rm -rf"}}},
		"place kind":   {Path: "work/a", Places: []mirror.Place{{Kind: "url", Value: "x"}}},
		"empty folder": {Path: "work/a", Places: []mirror.Place{{Kind: "folder", Value: " / "[:0]}}},
		"unknown key":  {Path: "work/a", Settings: map[string]json.RawMessage{"agent": json.RawMessage(`"x"`)}},
		"session":      {Path: "work/a", Settings: map[string]json.RawMessage{"session": json.RawMessage(`{"mode":"root"}`)}},
		"environments": {Path: "work/a", Settings: map[string]json.RawMessage{"environments": json.RawMessage(`[{"name":"x","kind":"staging"}]`)}},
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			dst := t.TempDir()
			started(t, testOptions(dst))
			dir := handWith(t, map[string]string{"notes/fine.md": "# Fine\n\nA harmless note.\n"}, "English",
				mirror.Projects{FormatVersion: mirror.ProjectsFormatVersion, Projects: []mirror.Project{good, bad}, Ignored: []string{"/home/alice/scratch"}})
			out := refusedImport(t, dst, dir)
			if !strings.Contains(out, "refused projects.json") {
				t.Fatalf("output:\n%s", out)
			}
			if pageBody(t, dst, "notes/fine.md") != nil {
				t.Fatal("a page was written by a refused import")
			}
			for _, q := range []string{"select count(*) from project_places", "select count(*) from project_settings", "select count(*) from folder_ignores"} {
				if n := countRows(t, dst, q); n != 0 {
					t.Fatalf("%s: %d rows written by a refused import", q, n)
				}
			}
		})
	}
}

func TestImportRefusesTaskAndViewPagesTheBookWouldNotRead(t *testing.T) {
	cases := map[string]map[string]string{
		"no front matter": {"tasks/t-abc.md": "# Just a note\n\nbody\n"},
		"id of another":   {"tasks/t-abc.md": "---\nkind: task\nid: t-other\ntitle: \"X\"\nstatus: todo\n---\n# X\n"},
		"bad status":      {"tasks/t-abc.md": "---\nkind: task\nid: t-abc\ntitle: \"X\"\nstatus: sleeping\n---\n# X\n"},
		"odd task path":   {"tasks/whatever.md": "---\nkind: task\nid: t-abc\ntitle: \"X\"\nstatus: todo\n---\n# X\n"},
	}
	for name, pages := range cases {
		t.Run(name, func(t *testing.T) {
			dst := t.TempDir()
			started(t, testOptions(dst))
			pages["notes/fine.md"] = "# Fine\n\nA harmless note.\n"
			out := refusedImport(t, dst, hand(t, pages, "English"))
			if !strings.Contains(out, "refused ") {
				t.Fatalf("output:\n%s", out)
			}
			if pageBody(t, dst, "notes/fine.md") != nil {
				t.Fatal("a page was written by a refused import")
			}
		})
	}
}

func TestRefusedImportLeavesTheLanguageAndTheSeededViewsAlone(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	seedOldView(t, dst)
	views := "select count(*) from docs where deleted = 0 and path like 'views/%'"
	before := countRows(t, dst, views)
	dir := hand(t, map[string]string{
		"notes/uno.md":      "# Uno\n\nUna nota.\n",
		"notes/untitled.md": "Senza titolo.\n",
	}, "Italian")
	refusedImport(t, dst, dir)
	d, err := openData(dst)
	if err != nil {
		t.Fatal(err)
	}
	var lang string
	if err := d.QueryRow("select v from memory_meta where k = 'language'").Scan(&lang); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if lang != "English" {
		t.Fatalf("a refused import switched the language to %q", lang)
	}
	if after := countRows(t, dst, views); after != before {
		t.Fatalf("a refused import removed seeded views: %d, then %d", before, after)
	}
}

func TestImportRefusesTwoPagesThatDifferOnlyInCase(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	dir := hand(t, map[string]string{
		"notes/Alpha.md": "# Alpha\n\nOne.\n",
		"notes/alpha.md": "# Alpha\n\nTwo, other text.\n",
	}, "English")
	out := refusedImport(t, dst, dir)
	if !strings.Contains(out, "only in case") {
		t.Fatalf("output:\n%s", out)
	}
	if pageBody(t, dst, "notes/Alpha.md") != nil || pageBody(t, dst, "notes/alpha.md") != nil {
		t.Fatal("a page was written by a refused import")
	}
}

func TestImportRefusesAFileAboveTheCapBeforeReadingIt(t *testing.T) {
	dst := t.TempDir()
	started(t, testOptions(dst))
	dir := hand(t, map[string]string{"notes/big.md": "# Big\n\nsmall at first.\n"}, "English")
	// the file grows past the cap (sparse, so cheap) while the manifest still lists the small one
	if err := os.Truncate(filepath.Join(dir, "notes", "big.md"), mirror.MaxFileSize+1); err != nil {
		t.Fatal(err)
	}
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("grown file: %v", err)
	}
	// a manifest that lists a size above the cap is refused at its own reading
	m, err := mirror.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Files[0].Size = mirror.MaxFileSize + 1
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, mirror.ManifestName), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "above") {
		t.Fatalf("listed size: %v", err)
	}
}

// stampsOf reads a page's created, updated and author straight from the database.
func stampsOf(t *testing.T, data, page string) (created, updated, by string) {
	t.Helper()
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.QueryRow("select created, updated, by from docs where path = ?", page).Scan(&created, &updated, &by); err != nil {
		t.Fatal(err)
	}
	return
}

func TestImportRoundTripKeepsCreatedUpdatedAndAuthor(t *testing.T) {
	src := seedInstance(t)
	d, err := openData(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("update docs set created = '2025-03-04T05:06:07.123Z', updated = '2026-01-02T03:04:05.678Z', by = 'bob' where path = 'notes/alpha.md'"); err != nil {
		t.Fatal(err)
	}
	d.Close()
	first := exportTo(t, src)

	dst := t.TempDir()
	started(t, testOptions(dst))
	var out bytes.Buffer
	if err := runImport(context.Background(), []string{"-data", dst, first}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	c, u, by := stampsOf(t, dst, "notes/alpha.md")
	if c != "2025-03-04T05:06:07.123Z" || u != "2026-01-02T03:04:05.678Z" || by != "bob" {
		t.Errorf("stamps after the round trip: %s %s %s", c, u, by)
	}
}

func TestImportRerunStampsPagesAnInterruptedImportLeftDatedByTheImport(t *testing.T) {
	src := seedInstance(t)
	d, err := openData(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("update docs set created = '2025-03-04T05:06:07.123Z', updated = '2026-01-02T03:04:05.678Z', by = 'bob' where path = 'notes/alpha.md'"); err != nil {
		t.Fatal(err)
	}
	d.Close()
	first := exportTo(t, src)
	dst := t.TempDir()
	started(t, testOptions(dst))
	if err := runImport(context.Background(), []string{"-data", dst, first}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// what an import killed between the write and the stamp leaves
	dd, err := openData(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dd.Exec("update docs set created = '2026-12-03T00:00:00.000Z', updated = '2026-12-03T00:00:00.000Z', by = 'owner' where path = 'notes/alpha.md'"); err != nil {
		t.Fatal(err)
	}
	if _, err := dd.Exec("update revisions set at = '2026-12-03T00:00:00.000Z', by = 'owner' where path = 'notes/alpha.md'"); err != nil {
		t.Fatal(err)
	}
	dd.Close()
	if err := runImport(context.Background(), []string{"-data", dst, first}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	c, u, by := stampsOf(t, dst, "notes/alpha.md")
	if c != "2025-03-04T05:06:07.123Z" || u != "2026-01-02T03:04:05.678Z" || by != "bob" {
		t.Errorf("stamps after the re-run: %s %s %s", c, u, by)
	}
}

func TestImportReadsAFormat1ExportAndDatesPagesByTheImport(t *testing.T) {
	src := seedInstance(t)
	dir := exportTo(t, src)
	// make it what version 1 wrote: no dates or author in the manifest
	mp := filepath.Join(dir, mirror.ManifestName)
	b, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	var m mirror.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for i := range m.Files {
		m.Files[i].Created, m.Files[i].Updated, m.Files[i].By = "", "", ""
	}
	m.FormatVersion = 1
	b, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp, b, 0o600); err != nil {
		t.Fatal(err)
	}

	dst := t.TempDir()
	started(t, testOptions(dst))
	var out bytes.Buffer
	if err := runImport(context.Background(), []string{"-data", dst, dir}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if pageBody(t, dst, "notes/alpha.md") == nil {
		t.Fatal("the page was not imported")
	}
	c, _, _ := stampsOf(t, dst, "notes/alpha.md")
	at, err := time.Parse(time.RFC3339Nano, c)
	if err != nil || time.Since(at) > time.Minute {
		t.Errorf("created %q is not the import's time", c)
	}
}

// seedOldView writes a view page as the first start of an earlier version did.
func seedOldView(t *testing.T, data string) {
	t.Helper()
	d, err := openData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := memory.New(d, nil).Write(t.Context(), "views/today.md", "# Today\n\nThe open tasks due today.\n", "kedalio"); err != nil {
		t.Fatal(err)
	}
}
