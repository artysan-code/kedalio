package mirror_test

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/memory"
	"kedalio/core/mirror"
	"kedalio/core/projects"
)

// fixture is a database with a page, a task, a diary entry, a saved view, a source hub page, a removed page, and a
// project with a place, a setting and an ignored folder.
func fixture(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := memory.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := projects.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	s := memory.New(d, nil)
	for path, body := range map[string]string{
		"notes/alpha.md":          "# Alpha\n\nfirst\n",
		"tasks/t-20261002-abc.md": "# Call Bob\n\n- [ ] dial\n",
		"diary/2026-10-02.md":     "# Day\n\nwrote it down\n",
		"views/open.md":           "---\ntitle: Open\n---\n",
		"sources/rfc.md":          "---\nkind: source\n---\n# RFC\n",
		"notes/gone.md":           "# Gone\n",
	} {
		if _, err := s.Write(ctx, path, body, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.ExecContext(ctx, "update docs set kind = 'source' where path = 'sources/rfc.md'"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, "update docs set deleted = 1 where path = 'notes/gone.md'"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"insert into project_places (kind, value, path, branch, created) values ('repo', 'https://example.com/a.git', 'work/a', 'main', 'x')",
		"insert into project_settings (path, name, value) values ('work/a', 'policy', '\"cloud\"')",
		"insert into memory_meta (k, v) values ('language', 'English')",
		"insert into folder_ignores (dir, created) values ('/home/alice/tmp', 'x')",
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExportWritesTheGoldenTreeAndItVerifies(t *testing.T) {
	d := fixture(t)
	dir := filepath.Join(t.TempDir(), "out")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := mirror.Export(context.Background(), d, dir, "1.1.0", now); err != nil {
		t.Fatal(err)
	}
	got := tree(t, dir)
	wantFiles := []string{"notes/alpha.md", "tasks/t-20261002-abc.md", "diary/2026-10-02.md", "views/open.md"}
	for _, f := range wantFiles {
		if _, ok := got[f]; !ok {
			t.Errorf("%s is not exported", f)
		}
	}
	if got["notes/alpha.md"] != "---\nkind: concept\n---\n# Alpha\n\nfirst\n" {
		t.Errorf("alpha body %q", got["notes/alpha.md"])
	}
	if len(got) != len(wantFiles)+2 {
		t.Errorf("files %d, want %d (source hub and removed page left out): %v", len(got), len(wantFiles)+2, keys(got))
	}
	wantProjects := `{
  "format_version": 1,
  "projects": [
    {
      "path": "work/a",
      "places": [
        {
          "kind": "repo",
          "value": "https://example.com/a.git",
          "branch": "main"
        }
      ],
      "settings": {
        "policy": "cloud"
      }
    }
  ],
  "ignored": [
    "/home/alice/tmp"
  ],
  "views": [
    {
      "name": "open",
      "page": "views/open.md"
    }
  ]
}
`
	if got[mirror.ProjectsName] != wantProjects {
		t.Errorf("projects.json:\n%s", got[mirror.ProjectsName])
	}
	m, err := mirror.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Language != "English" || m.KedalioVersion != "1.1.0" || !m.Created.Equal(now) {
		t.Errorf("manifest header %+v", m)
	}
	if err := mirror.VerifyDir(dir, m); err != nil {
		t.Fatal(err)
	}
}

func keys(m map[string]string) []string {
	var k []string
	for f := range m {
		k = append(k, f)
	}
	return k
}

func TestExportFilesAreOwnerOnly(t *testing.T) {
	d := fixture(t)
	dir := filepath.Join(t.TempDir(), "out")
	if err := mirror.Export(context.Background(), d, dir, "dev", time.Now()); err != nil {
		t.Fatal(err)
	}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		want := fs.FileMode(0o600)
		if e.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s is %v, want %v", p, info.Mode().Perm(), want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExportRefusesAFolderThatIsNotEmptyAndTouchesNothing(t *testing.T) {
	d := fixture(t)
	dir := t.TempDir()
	keep := filepath.Join(dir, "mine.txt")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := mirror.Export(context.Background(), d, dir, "dev", time.Now())
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("err = %v", err)
	}
	if got := tree(t, dir); len(got) != 1 || got["mine.txt"] != "x" {
		t.Errorf("folder changed: %v", keys(got))
	}
}

func TestExportMakesAnExistingEmptyFolderOwnerOnly(t *testing.T) {
	d := fixture(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := mirror.Export(context.Background(), d, dir, "dev", time.Now()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v, %v", info.Mode().Perm(), err)
	}
}

func TestExportDoesNotFollowASymlinkPlantedAfterTheCheck(t *testing.T) {
	d := fixture(t)
	dir := filepath.Join(t.TempDir(), "out")
	outside := t.TempDir()
	mirror.SetAfterPrepare(func(dir string) {
		if err := os.Symlink(outside, filepath.Join(dir, "notes")); err != nil {
			t.Fatal(err)
		}
	})
	defer mirror.SetAfterPrepare(nil)
	if err := mirror.Export(context.Background(), d, dir, "dev", time.Now()); err == nil {
		t.Fatal("export followed or ignored the planted link")
	}
	if got := tree(t, outside); len(got) != 0 {
		t.Errorf("something was written outside: %v", keys(got))
	}
}

func TestExportCleanupKeepsAFilePlantedAfterTheCheck(t *testing.T) {
	d := fixture(t)
	dir := t.TempDir()
	mirror.SetAfterPrepare(func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	defer mirror.SetAfterPrepare(nil)
	if err := mirror.Export(context.Background(), d, dir, "dev", time.Now()); err == nil {
		t.Fatal("export replaced a file that was there")
	}
	got := tree(t, dir)
	if len(got) != 1 || got["projects.json"] != "mine" {
		t.Errorf("after the failure: %v", keys(got))
	}
}

func TestExportRefusesPagesThatDifferOnlyInCase(t *testing.T) {
	d := fixture(t)
	if _, err := memory.New(d, nil).Write(context.Background(), "notes/Alpha.md", "# Other\n", "alice"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	err := mirror.Export(context.Background(), d, dir, "dev", time.Now())
	if err == nil || !strings.Contains(err.Error(), "notes/Alpha.md") || !strings.Contains(err.Error(), "notes/alpha.md") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the folder it made was left behind")
	}
}

func TestPageFileRefusesAColon(t *testing.T) {
	for _, p := range []string{"notes/a:b.md", "notes/x:/y.md", "a:b.md"} {
		if _, err := mirror.PageFile(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
}

func TestExportIntoAnEmptyFolderWorks(t *testing.T) {
	d := fixture(t)
	if err := mirror.Export(context.Background(), d, t.TempDir(), "dev", time.Now()); err != nil {
		t.Fatal(err)
	}
}

// The pages 1.15.0 made for what a web chat said are records of the kind «source», which an export leaves to the
// originals; these are the memory's own text, so they are in it.
func TestTheExportStillHoldsOldWebPages(t *testing.T) {
	d := fixture(t)
	body := "---\nkind: source\n---\n# Tea (from the web)\n\nAlice drinks green tea.\n"
	s := memory.New(d, nil)
	if _, err := s.Write(context.Background(), "web/notes/tea.web.md", body, "oauth:Claude [cloud]"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := mirror.Export(context.Background(), d, dir, "dev", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, dir)["web/notes/tea.web.md"]; got != body {
		t.Errorf("exported %q", got)
	}
}
