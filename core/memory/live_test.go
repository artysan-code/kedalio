package memory

import (
	"context"
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"kedalio/core/db"
)

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := Migrate(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	s := New(d, nil)
	t.Cleanup(func() { s.Close() })
	return s
}

// Whatever two processes write, what is kept of the pages is what a first reading of them says.
func TestWhatIsKeptOfThePagesIsWhatTheySay(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "core.db")
	a, b := openStore(t, path), openStore(t, path)
	r := rand.New(rand.NewSource(3))
	bodies := []string{
		"---\naka: Other %d\n---\n# P\n\ntext\n", "# P\n\nParent page: [[notes/p%d]]\n", "# P\n\npagina madre [[notes/p%d]]\n",
		"# P\n\n## Relations\n\n- works_with [[notes/p%d]] (until 2026-09)\n", "---\nsummarised: diary/weeks/w%d\n---\n# P\n", "# P\n\nplain %d\n",
	}
	for i := range 150 {
		s, p := []*Store{a, b}[r.Intn(2)], fmt.Sprintf("notes/p%d.md", r.Intn(12))
		switch r.Intn(6) {
		case 0:
			_ = s.Remove(ctx, p, "test") // it may not be there
		case 1:
			_, _ = s.Restore(ctx, p, 1, "test")
		case 2:
			_ = s.SetStamps(ctx, p, "2025-01-02T03:04:05Z", "", "")
		default:
			if _, err := s.Write(ctx, p, fmt.Sprintf(bodies[r.Intn(len(bodies))], i%12), "test"); err != nil {
				t.Fatal(err)
			}
		}
		fresh := New(a.db, nil)
		want, _, err := fresh.sayings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for name, s := range map[string]*Store{"the one that may have written": s, "one process": a, "the other": b} {
			got, _, err := s.sayings(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("step %d, %s: kept %v, the pages say %v", i, name, got, want)
			}
		}
	}
}

// The lists of pages and the authors' last pages are read from an index, not from the texts.
func TestListsOfPagesDoNotReadTheTexts(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "core.db"))
	for query, index := range map[string]string{
		"select path, title, kind from docs where deleted = 0 and (path not like 'tasks/%' or kind in ('task', 'episode')) order by path": "COVERING INDEX docs_heads",
		"select path, updated from docs where deleted = 0 and kind = 'episode' order by path":                                             "COVERING INDEX docs_heads",
		"select path from revisions indexed by revisions_at where by = 'x' and at >= '2026' group by path order by max(at) desc":          "revisions_at (at>?)",
	} {
		rows, err := s.db.Query("explain query plan " + query)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		if got := strings.Join(plan, "; "); !strings.Contains(got, index) {
			t.Errorf("%s\nreads %s, want %s", query, got, index)
		}
	}
	if _, err := s.PathsBy(context.Background(), "x", time.Now()); err != nil {
		t.Error(err)
	}
}
