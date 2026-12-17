package ui

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// writePage puts a page in the core a test started.
func writePage(t *testing.T, r *Reader, path, body string) {
	t.Helper()
	zero := 0
	if _, err := r.c.Call(context.Background(), "memory_write", map[string]any{"op": "write", "path": path, "base_rev": &zero, "body": body}); err != nil {
		t.Fatal(err)
	}
}

// withGraph makes the page's reading of the graph answer g (what a core with `what=graph` will answer), for one test.
func withGraph(t *testing.T, g *GraphData, err error) {
	t.Helper()
	old := readGraph
	readGraph = func(ctx context.Context, s *Server, rd *Reader, folder string) (*GraphData, error) { return g, err }
	t.Cleanup(func() { readGraph = old })
}

var rowRe = regexp.MustCompile(`<li class="row"([^>]*)>`)

func attr(tag, name string) string {
	m := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(tag)
	if m == nil {
		return "<none>"
	}
	return m[1]
}

func TestPagesListCarriesWhatTheScriptSorts(t *testing.T) {
	r := startCore(t)
	writePage(t, r, "projects/alpha.md", "# Alpha\n\nfirst\n")
	writePage(t, r, "notes/beta.md", "---\nuntil: 2020-01-01\n---\n# Beta\n\nsecond\n")
	writePage(t, r, "gamma.md", "# Gamma\n\nloose\n")
	withGraph(t, &GraphData{Nodes: []GNode{{Path: "projects/alpha.md", Degree: 7}, {Path: "notes/beta.md", Degree: 2}}}, nil)
	p := newPage(t, fixtureHub(r))
	p.enter()
	b := p.get("/pages").Body.String()
	if !strings.Contains(b, `data-state="ready"`) {
		t.Fatalf("pages:\n%s", b)
	}
	rows := rowRe.FindAllStringSubmatch(b, -1)
	if len(rows) < 3 {
		t.Fatalf("%d rows, want at least the 3 written:\n%s", len(rows), b)
	}
	byPath := map[string]string{}
	for _, m := range rows {
		byPath[attr(m[1], "data-path")] = m[1]
	}
	if a := byPath["projects/alpha.md"]; attr(a, "data-degree") != "7" || attr(a, "data-area") != "Projects" || attr(a, "data-updated") == "<none>" {
		t.Errorf("alpha: %s", a)
	}
	if _, ok := byPath["views/today.md"]; ok {
		t.Errorf("a saved view of the core is listed: %v", byPath)
	}
	if byPath["gamma.md"] == "" || byPath["notes/beta.md"] == "" {
		t.Fatalf("pages are missing: %v", byPath)
	}
	if g := byPath["gamma.md"]; attr(g, "data-area") != "" || attr(g, "data-degree") != "0" {
		t.Errorf("a page with no folder and no links: %s", g)
	}
	if bt := byPath["notes/beta.md"]; attr(bt, "data-due") != "expired" {
		t.Errorf("beta is past its date: %s", bt)
	}
	if strings.Contains(b, `name="sort" value="degree" disabled`) {
		t.Error("most linked is off although the graph came")
	}
	if !strings.Contains(b, `data-state="ready"`) || !strings.Contains(b, `name="sort"`) {
		t.Error("the control of the order is missing")
	}
}

func TestPagesMostLinkedIsOffWithItsReason(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		word string
	}{
		"too old":    {ErrTooOld, "chiede un core più recente"},
		"needs full": {ErrNeedsFull, "accesso completo"},
		"slow":       {context.DeadlineExceeded, "non si riesce a leggere"},
		"other":      {errors.New("boom"), "non si riesce a leggere"},
	} {
		t.Run(name, func(t *testing.T) {
			r := startCoreIn(t, "italian")
			writePage(t, r, "projects/alpha.md", "# Alpha\n\nfirst\n")
			withGraph(t, nil, tc.err)
			p := newPage(t, fixtureHub(r))
			p.enter()
			b := p.get("/pages").Body.String()
			if !strings.Contains(b, `value="degree" disabled`) || !strings.Contains(b, tc.word) {
				t.Errorf("most linked should be off, saying why (%q):\n%s", tc.word, b)
			}
			if !strings.Contains(b, `data-state="ready"`) || !strings.Contains(b, "Alpha") {
				t.Errorf("the list still shows:\n%s", b)
			}
		})
	}
}

func TestPagesStates(t *testing.T) {
	r := startCore(t)
	p := newPage(t, fixtureHub(r))
	p.enter()
	empty := &Reader{c: emptyList{r.c}, Caps: r.Caps, Lang: r.Lang}
	pe := newPage(t, fixtureHub(empty))
	pe.enter()
	if b := pe.get("/pages").Body.String(); !strings.Contains(b, `data-state="empty"`) || strings.Contains(b, `<li class="row"`) {
		t.Errorf("a memory without pages is the empty state:\n%s", b)
	}
	slow := &Reader{c: failing{r.c, "memory_list", context.DeadlineExceeded}, Caps: r.Caps, Lang: r.Lang}
	ps := newPage(t, fixtureHub(slow))
	ps.enter()
	if b := ps.get("/pages").Body.String(); !strings.Contains(b, `data-state="slow"`) {
		t.Errorf("slow:\n%s", b)
	}
	broken := &Reader{c: failing{r.c, "memory_list", errors.New("the server said no")}, Caps: r.Caps, Lang: r.Lang}
	pb := newPage(t, fixtureHub(broken))
	pb.enter()
	if b := pb.get("/pages").Body.String(); !strings.Contains(b, `data-state="error"`) {
		t.Errorf("error:\n%s", b)
	}
}

func TestPagesTitlesAndAreasAreText(t *testing.T) {
	r := startCore(t)
	writePage(t, r, "x/evil.md", "# <script>alert(1)</script>\n\nbody\n")
	withGraph(t, nil, ErrTooOld)
	p := newPage(t, fixtureHub(r))
	p.enter()
	b := p.get("/pages").Body.String()
	if strings.Contains(b, "<script>alert") || !strings.Contains(b, "&lt;script&gt;") {
		t.Errorf("a title is text:\n%s", b)
	}
}

func TestAreaOf(t *testing.T) {
	for path, want := range map[string]string{
		"gamma.md":                  "",
		"projects/alpha.md":         "Projects",
		"casa/orto/calendario.md":   "Casa / Orto",
		"viaggi/portogallo-2027.md": "Viaggi",
	} {
		if got := areaOf(path); got != want {
			t.Errorf("areaOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestDueRanks(t *testing.T) {
	// the more overdue a page, the earlier; a page never checked comes before one checked long ago
	if !(dueRank("expired", 300) < dueRank("expired", 15)) {
		t.Error("the older date comes first")
	}
	if !(dueRank("check", neverChecked) < dueRank("check", 90) && dueRank("check", 90) < dueRank("check", 30)) {
		t.Error("never checked, then longest ago")
	}
	if !(dueRank("expired", 1) < dueRank("check", neverChecked)) {
		t.Error("past their date come before the rest")
	}
}

// emptyList answers the list of pages with none (a fresh core starts with a few pages of its own).
type emptyList struct{ Caller }

func (e emptyList) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	if tool == "memory_list" {
		return json.RawMessage(`{"documents":[]}`), nil
	}
	return e.Caller.Call(ctx, tool, args)
}

func TestGraphIsAWordOfTheActivity(t *testing.T) {
	if k, _ := verb(Activity{Tool: "memory_list", Op: "graph"}); k != "v.graph" {
		t.Errorf("a look at the map is %q", k)
	}
	for _, code := range []string{"en", "it"} {
		if got := locAt(code).T("v.graph"); got == "v.graph" || got == "" {
			t.Errorf("%s: no words for the map", code)
		}
	}
}

func TestTheFontIsInterAndItsLicenceIsBesideIt(t *testing.T) {
	sub := staticSub()
	for _, f := range []string{"inter.woff2", "OFL-inter.txt", "pages.js", "app.js", "ui.css"} {
		if _, err := fs.Stat(sub, f); err != nil {
			t.Errorf("%s is not in the program: %v", f, err)
		}
	}
	for _, f := range []string{"kedalio-display.woff2", "kedalio-text.woff2", "OFL-bricolage.txt"} {
		if _, err := fs.Stat(sub, f); err == nil {
			t.Errorf("%s should be gone: the look has one font", f)
		}
	}
	css, _ := fs.ReadFile(sub, "ui.css")
	if strings.Contains(string(css), "http://") || strings.Contains(string(css), "https://") || strings.Contains(string(css), "@import") {
		t.Error("the style sheet asks for nothing from outside")
	}
}

func TestThePagesScriptIsOnlyOnThePagesScreen(t *testing.T) {
	r := startCore(t)
	withGraph(t, nil, ErrTooOld)
	p := newPage(t, fixtureHub(r))
	p.enter()
	for path, want := range map[string]bool{"/pages": true, "/": false, "/activity": false, "/search?q=a": false} {
		if got := strings.Contains(p.get(path).Body.String(), "/static/pages.js"); got != want {
			t.Errorf("%s: pages.js is loaded = %v, want %v", path, got, want)
		}
	}
}

func TestPagesMostLinkedIsOffWhenTheGraphIsCut(t *testing.T) {
	r := startCoreIn(t, "italian")
	writePage(t, r, "projects/alpha.md", "# Alpha\n\nfirst\n")
	withGraph(t, &GraphData{Nodes: []GNode{{Path: "projects/alpha.md", Degree: 7}}, More: true}, nil)
	p := newPage(t, fixtureHub(r))
	p.enter()
	b := p.get("/pages").Body.String()
	if !strings.Contains(b, `value="degree" disabled`) || !strings.Contains(b, "più grande") || strings.Contains(b, `class="deg"`) {
		t.Errorf("a cut graph must not show degrees:\n%s", b)
	}
}
