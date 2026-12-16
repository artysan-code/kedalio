package memory

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLinkMapShape(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "notes/a.md", "# Alpha\n\nSecret body text. [[b]] [[b]] [[notes/c]] [[Ghost]] [[a]]", "test"))
	must(s.Write(ctx, "notes/b.md", "# Beta\n\n[[a]]", "test"))
	must(s.Write(ctx, "notes/c.md", "# Gamma", "test"))
	must(s.Write(ctx, "other/d.md", "# Delta\n\n[[a]]", "test"))
	must(s.Write(ctx, "tasks/t-1.md", "# A task\n\n[[a]]", "test"))
	must(s.Write(ctx, "tasks/t-1/log.md", "# A log\n\n[[a]]", "test"))

	m := must(s.LinkMap(ctx, "", 0))
	var paths []string
	for _, n := range m.Nodes {
		paths = append(paths, n.Path)
		if n.Title == "" || len(n.Updated) != 10 {
			t.Errorf("node %+v: title or day missing", n)
		}
	}
	if want := []string{"notes/a.md", "notes/b.md", "notes/c.md", "other/d.md"}; !reflect.DeepEqual(paths, want) {
		t.Fatalf("nodes %v, want %v (sorted, no tasks, no logs)", paths, want)
	}
	if m.Total != 4 || m.More {
		t.Errorf("total %d more %v", m.Total, m.More)
	}
	// a->b once (not twice), a->c, b->a, d->a; no Ghost, no self link, no task
	want := [][2]int{{0, 1}, {0, 2}, {1, 0}, {3, 0}}
	if !reflect.DeepEqual(m.Links, want) {
		t.Errorf("links %v, want %v", m.Links, want)
	}
	if got := []int{m.Nodes[0].Degree, m.Nodes[1].Degree, m.Nodes[2].Degree, m.Nodes[3].Degree}; !reflect.DeepEqual(got, []int{4, 2, 1, 1}) {
		t.Errorf("degrees %v", got)
	}
	if strings.Contains(fmt.Sprint(m), "Secret body") {
		t.Error("a page's text is in the map")
	}
}

func TestLinkMapFolderAndLimit(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "n/hub.md", "# Hub\n\n[[x]] [[y]] [[z]]", "test"))
	must(s.Write(ctx, "n/x.md", "# X\n\n[[hub]]", "test"))
	must(s.Write(ctx, "n/y.md", "# Y", "test"))
	must(s.Write(ctx, "n/z.md", "# Z", "test"))
	must(s.Write(ctx, "m/w.md", "# W\n\n[[hub]]", "test"))

	f := must(s.LinkMap(ctx, "n/", 0))
	if f.Total != 4 || len(f.Nodes) != 4 || len(f.Links) != 4 {
		t.Errorf("folder: %+v", f)
	}
	// the most linked are kept: hub (4 links incl. x->hub... within the folder 4), then x
	l := must(s.LinkMap(ctx, "", 2))
	if l.Total != 5 || !l.More || len(l.Nodes) != 2 {
		t.Fatalf("limit: %+v", l)
	}
	if l.Nodes[0].Path != "n/hub.md" || l.Nodes[1].Path != "n/x.md" {
		t.Errorf("kept %v %v, want hub and x", l.Nodes[0].Path, l.Nodes[1].Path)
	}
	if !reflect.DeepEqual(l.Links, [][2]int{{0, 1}, {1, 0}}) {
		t.Errorf("links among the kept: %v", l.Links)
	}
	if l.Nodes[0].Degree != 2 || l.Nodes[1].Degree != 2 {
		t.Errorf("degrees follow the links shown: %+v", l.Nodes)
	}
}

func TestLinkMapResolvesAnAka(t *testing.T) {
	s, _ := memStore(t)
	must(s.Write(ctx, "people/alice-smith.md", "---\naka: [Ali]\n---\n# Alice\n", "test"))
	must(s.Write(ctx, "notes/a.md", "See [[ali]].", "test"))
	m := must(s.LinkMap(ctx, "", 0))
	if len(m.Links) != 1 {
		t.Errorf("links %v", m.Links)
	}
}

func TestLinkMapFiveThousandPages(t *testing.T) {
	s, _ := memStore(t)
	const n, per = 5000, 3
	// about 4 KB a page, front matter dashes and an alias line included, so the scans of the bodies are in the time
	body := "---\ntitle: x\naliases: [Old name]\n---\n" + strings.Repeat("A line of text with [[page1]] and words. ", 95)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("area%d/page%d.md", i%20, i)
		if _, err := tx.ExecContext(ctx, `insert into docs (path, title, body, kind, rev, created, updated, by, deleted)
			values (?, ?, ?, 'note', 1, '2026-01-01T00:00:00Z', '2026-12-16T10:00:00Z', 'test', 0)`, p, fmt.Sprintf("Page %d", i), body); err != nil {
			t.Fatal(err)
		}
		for k := 1; k <= per; k++ {
			if _, err := tx.ExecContext(ctx, "insert or ignore into links (src, dst, rel) values (?, ?, '')",
				p, fmt.Sprintf("page%d", (i*7+k*131)%n)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	m := must(s.LinkMap(ctx, "", 5000))
	took := time.Since(start)
	rows := make([][]any, len(m.Nodes))
	for i, n := range m.Nodes {
		rows[i] = []any{n.Path, n.Title, n.Updated, n.Degree}
	}
	wire, _ := json.Marshal(map[string]any{"nodes": rows, "links": m.Links, "total": m.Total, "more": m.More})
	t.Logf("5000 pages, %d links: %v, %d bytes as sent", len(m.Links), took, len(wire))
	if len(m.Nodes) != n || len(m.Links) < 14000 {
		t.Errorf("nodes %d links %d", len(m.Nodes), len(m.Links))
	}
	if took > 2*time.Second {
		t.Errorf("took %v", took)
	}
}
