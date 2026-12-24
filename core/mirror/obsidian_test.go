package mirror_test

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
	"kedalio/core/memory"
	"kedalio/core/mirror"
	"kedalio/core/projects"
	"kedalio/core/tasks"
)

// What these tests stand for: an export folder opened as a vault in Obsidian must give the graph the memory has. Obsidian
// is not run; its documented rules (help.obsidian.md, "Internal links" and "Accepted file formats") are applied here:
// a [[target]] is a path from the vault root or a bare name, with or without .md, matched without regard to case; a bare
// name goes to the file with the shortest path; "#heading", "^block" and "|label" are not part of the target.

var obsLink = regexp.MustCompile(`!?\[\[([^\]\n]*)\]\]`)

// obsidianResolve returns the file a link target opens in a vault holding files, "" when it opens nothing.
func obsidianResolve(files []string, raw string) string {
	t := raw
	if i := strings.IndexByte(t, '|'); i >= 0 {
		t = t[:i]
	}
	if i := strings.IndexAny(t, "#^"); i >= 0 {
		t = t[:i]
	}
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	t = strings.TrimSuffix(strings.ToLower(t), ".md")
	best := ""
	for _, f := range files {
		l := strings.TrimSuffix(strings.ToLower(f), ".md")
		if l == t {
			return f // a full path is exact
		}
		if !strings.Contains(t, "/") && path.Base(l) == t && (best == "" || len(f) < len(best)) {
			best = f
		}
	}
	return best
}

// obsidianVault is a database with the recall-eval pages, a task, and pages with names that are hard on Obsidian.
func obsidianVault(t *testing.T) (*sql.DB, []string) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	for _, m := range []func(context.Context, *sql.DB) error{memory.Migrate, projects.Migrate, tasks.Migrate} {
		if err := m(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	s := memory.New(d, nil)
	root := filepath.Join("..", "recalleval", "testdata", "memory")
	err = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		_, err = s.Write(ctx, filepath.ToSlash(rel), string(body), "alice")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	b := tasks.NewBook(s, d, "alice", time.UTC, "test")
	task, err := b.Add(ctx, tasks.Input{Title: "Call Bob: about the invoice"})
	if err != nil {
		t.Fatal(err)
	}
	var tricky []string
	for p, body := range map[string]string{
		"notes/Café Ünïcode.md":  "# Café\n\nsee [[notes/with space]] and [[Café Ünïcode|the café]] and [[people/karen-adler]]\n",
		"notes/with space.md":    "# With space\n\nback to [[notes/Café Ünïcode.md]], [[WITH SPACE#heading]], [[with space^block]]\n",
		"notes/c#sharp.md":       "# C sharp\n\nlinked from [[notes/with space]]\n",
		"notes/a^b.md":           "# Caret\n",
		"notes/[draft] plan.md":  "# Draft\n",
		"notes/.hidden.md":       "# Hidden\n",
		"deep/er/notes/alpha.md": "# Alpha deep\n",
		"notes/alpha.md":         "# Alpha\n\nthe task: [[" + task.ID + "]] and the day [[diary/2026-10-05]] and [[projects/website-redesign]]; deep one: [[deep/er/notes/alpha]]; nowhere: [[nothing-here]]\n",
	} {
		if _, err := s.Write(ctx, p, body, "alice"); err != nil {
			t.Logf("memory refuses %q: %v", p, err)
			continue
		}
		tricky = append(tricky, p)
	}
	return d, tricky
}

func TestExportOpensAsAGraphInObsidian(t *testing.T) {
	d, _ := obsidianVault(t)
	dir := filepath.Join(t.TempDir(), "out")
	if err := mirror.Export(context.Background(), d, dir, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	var files []string
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && strings.HasSuffix(p, ".md") {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	var pages []string
	for _, f := range files {
		pages = append(pages, f)
		if why := mirror.ObsidianProblem(f); why != "" {
			t.Logf("file name Obsidian would not take: %s (%s)", f, why)
		}
	}
	know := memory.MakeAkaResolver(pages, nil)
	resolved, unresolved := 0, 0
	for _, f := range files {
		body, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range obsLink.FindAllStringSubmatch(string(body), -1) {
			got, want := obsidianResolve(files, m[1]), ""
			// the page the memory itself resolves this link to
			target := m[1]
			if i := strings.IndexAny(target, "|#^"); i >= 0 {
				target = target[:i]
			}
			want = know(strings.TrimSpace(target))
			if got != "" {
				resolved++
			} else {
				unresolved++
			}
			if !strings.EqualFold(got, want) {
				t.Errorf("%s: [[%s]] opens %q in Obsidian but the memory has it at %q", f, m[1], got, want)
			}
		}
	}
	t.Logf("links: %d resolve, %d do not", resolved, unresolved)
	if resolved == 0 {
		t.Fatal("no link was checked")
	}
}

// The memory keeps these names as they are (an import reads a page's path back from its file), so the export cannot
// rename them: ObsidianProblem finds exactly them, and the command says so.
func TestObsidianProblemFindsTheNamesObsidianCannotLink(t *testing.T) {
	for file, bad := range map[string]bool{
		"notes/alpha.md":          false,
		"notes/Café Ünïcode.md":   false,
		"notes/with space.md":     false,
		"tasks/t-20261002-abc.md": false,
		"notes/c#sharp.md":        true,
		"notes/a^b.md":            true,
		"notes/[draft] plan.md":   true,
		"notes/.hidden.md":        true,
		".obsidian/x.md":          true,
		"notes/dot./x.md":         true,
	} {
		if got := mirror.ObsidianProblem(file) != ""; got != bad {
			t.Errorf("%q: problem = %v, want %v", file, got, bad)
		}
	}
}
