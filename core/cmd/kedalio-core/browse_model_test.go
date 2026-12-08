package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type fakeBrowse struct {
	pages   map[string]browsePage
	links   map[string]browseLinks
	recent  []browseItem
	hits    map[string][]browseItem
	stats   browseStats
	audit   []browseFinding
	failing bool
}

func (f *fakeBrowse) List(prefix string, limit int) ([]browseItem, error) {
	if f.failing {
		return nil, errors.New("db down")
	}
	var out []browseItem
	for _, it := range f.recent {
		if strings.HasPrefix(it.Path, prefix) {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakeBrowse) Search(q string, limit int) ([]browseItem, error) {
	if f.failing {
		return nil, errors.New("db down")
	}
	return f.hits[q], nil
}

func (f *fakeBrowse) Page(path string) (browsePage, error) {
	p, ok := f.pages[path]
	if !ok {
		return browsePage{}, fmt.Errorf("no page %s", path)
	}
	return p, nil
}

func (f *fakeBrowse) Links(path string) (browseLinks, error) { return f.links[path], nil }
func (f *fakeBrowse) Stats() (browseStats, error)            { return f.stats, nil }
func (f *fakeBrowse) Audit() ([]browseFinding, error)        { return f.audit, nil }

// fakeRender gives one line per Markdown line and takes every [[x]] as a link, numbered at the end.
func fakeRender(md string, width int, color bool) ([]string, []string) {
	var lines, links []string
	for _, l := range strings.Split(md, "\n") {
		for {
			i := strings.Index(l, "[[")
			j := strings.Index(l, "]]")
			if i < 0 || j < i {
				break
			}
			links = append(links, l[i+2:j])
			l = l[:i] + fmt.Sprintf("<%d>", len(links)) + l[j+2:]
		}
		lines = append(lines, l)
	}
	return lines, links
}

func newFake() *fakeBrowse {
	return &fakeBrowse{
		recent: []browseItem{{"projects/acme/plan", "Acme plan"}, {"people/alice", "Alice"}, {"notes/x", ""}},
		pages: map[string]browsePage{
			"projects/acme/plan": {"Acme plan", "Plan with [[alice]] and [[ghost]]"},
			"people/alice":       {"Alice", "Works at acme"},
			"notes/x":            {"x", "no links"},
		},
		links: map[string]browseLinks{
			"projects/acme/plan": {
				Out:     []browseLink{{"alice", "people/alice", ""}, {"ghost", "", "blocks"}},
				Back:    []string{"people/alice"},
				Related: []browseRelated{{"notes/x", "part_of"}},
			},
			"people/alice": {Back: []string{"projects/acme/plan"}},
		},
		hits:  map[string][]browseItem{"acme": {{"projects/acme/plan", "Acme plan"}, {"people/alice", "Alice"}}},
		stats: browseStats{Pages: 3, Words: 40, Tasks: 1, DatabaseBytes: 4096, Areas: []browseArea{{"people", 1, 5}}, Largest: []browseItem{{"projects/acme/plan", ""}}},
		audit: []browseFinding{{Name: "orphans", Count: 2, Paths: []string{"notes/x"}, More: true}, {Name: "too_long"}},
	}
}

func newModel(f *fakeBrowse, height int) *browseModel {
	m := &browseModel{Src: f, Render: fakeRender, Width: 80, Height: height}
	m.Start()
	return m
}

func has(out []string, sub string) bool { return strings.Contains(strings.Join(out, "\n"), sub) }

func TestBrowseStartHome(t *testing.T) {
	m := &browseModel{Src: newFake(), Render: fakeRender, Width: 80}
	out := m.Start()
	for _, want := range []string{"read only", "/query", "1. projects/acme/plan  Acme plan", "3. notes/x"} {
		if !has(out, want) {
			t.Errorf("home lacks %q:\n%s", want, strings.Join(out, "\n"))
		}
	}
	f := newFake()
	f.failing = true
	m = &browseModel{Src: f, Render: fakeRender}
	if out := m.Start(); !has(out, "error: db down") || !has(out, "/query") {
		t.Errorf("home on a failing source: %v", out)
	}
}

func TestBrowseCommands(t *testing.T) {
	tests := []struct {
		name  string
		steps []string // inputs; the last one is checked
		want  []string // substrings of the last output
		not   []string
		quit  bool
		depth int // stack depth after
	}{
		{"search", []string{"/acme"}, []string{"2 results for \"acme\"", "1. projects/acme/plan", "2. people/alice"}, nil, false, 2},
		{"search empty query", []string{"/"}, []string{"error: nothing to search"}, nil, false, 1},
		{"search no results", []string{"/zzz"}, []string{"no results for \"zzz\""}, nil, false, 1},
		{"search after a list", []string{"ls", "/acme"}, []string{"1. "}, nil, false, 3},
		{"ls all", []string{"ls"}, []string{"3 pages under \"\"", "3. notes/x"}, nil, false, 2},
		{"ls prefix", []string{"ls people"}, []string{"1 pages under \"people\"", "1. people/alice"}, []string{"acme"}, false, 2},
		{"ls empty", []string{"ls nothing"}, []string{"no pages under \"nothing\""}, nil, false, 1},
		{"open from home", []string{"2"}, []string{"Alice (people/alice)", "Works at acme"}, nil, false, 2},
		{"open from results", []string{"/acme", "2"}, []string{"Alice (people/alice)"}, nil, false, 3},
		{"open page link resolved", []string{"1", "1"}, []string{"Alice (people/alice)"}, nil, false, 3},
		{"open page link unresolved", []string{"1", "2"}, []string{"error: no page ghost"}, nil, false, 2},
		{"page shows numbered links", []string{"1"}, []string{"Plan with <1> and <2>"}, nil, false, 2},
		{"N out of range high", []string{"9"}, []string{"error: 9 is out of range (1-3)"}, nil, false, 1},
		{"N out of range zero", []string{"0"}, []string{"out of range"}, nil, false, 1},
		{"N negative", []string{"-1"}, []string{"out of range"}, nil, false, 1},
		{"N with no items", []string{"3", "1"}, []string{"error: nothing to open here"}, nil, false, 2},
		{"backlinks", []string{"1", "b"}, []string{"linked from projects/acme/plan", "1. people/alice"}, nil, false, 3},
		{"backlinks none", []string{"3", "b"}, []string{"no page links to notes/x"}, nil, false, 2},
		{"forward links", []string{"1", "o"}, []string{"1. alice -> people/alice", "2. ghost  (no such page)  [blocks]", "3. notes/x  [part_of this]"}, nil, false, 3},
		{"forward links none", []string{"2", "o"}, []string{"people/alice links nowhere"}, nil, false, 2},
		{"open from links view", []string{"1", "b", "1"}, []string{"Alice (people/alice)"}, nil, false, 4},
		{"links of links view", []string{"1", "b", "o"}, []string{"links of projects/acme/plan"}, nil, false, 4},
		{"b without page", []string{"b"}, []string{"error: open a page first"}, nil, false, 1},
		{"o without page", []string{"ls", "o"}, []string{"error: open a page first"}, nil, false, 2},
		{"stats", []string{"s"}, []string{"3 pages, 40 words, 1 tasks, database 4096 bytes", "people: 1 pages, 5 words", "1. projects/acme/plan"}, nil, false, 2},
		{"open from stats", []string{"s", "1"}, []string{"Acme plan (projects/acme/plan)"}, nil, false, 3},
		{"audit", []string{"a"}, []string{"orphans: 2 (more not listed)", "1. notes/x", "too_long: 0"}, nil, false, 2},
		{"open from audit", []string{"a", "1"}, []string{"x (notes/x)"}, nil, false, 3},
		{"help", []string{"?"}, []string{"/query search"}, nil, false, 1},
		{"quit", []string{"q"}, nil, nil, true, 1},
		{"unknown", []string{"zap"}, []string{"error: unknown command \"zap\""}, nil, false, 1},
		{"blank input", []string{"   "}, nil, nil, false, 1},
		{"back at start", []string{".."}, []string{"error: already at the start"}, nil, false, 1},
		{"back from results", []string{"ls", ".."}, []string{"recent pages:"}, nil, false, 1},
		{"back from page", []string{"/acme", "1", ".."}, []string{"2 results for"}, nil, false, 2},
		{"back from links", []string{"1", "b", ".."}, []string{"Plan with <1>"}, nil, false, 2},
		{"back from stats", []string{"s", ".."}, []string{"recent pages:"}, nil, false, 1},
		{"back from audit", []string{"a", ".."}, []string{"recent pages:"}, nil, false, 1},
		{"back twice", []string{"1", "b", "..", ".."}, []string{"recent pages:"}, nil, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModel(newFake(), 0)
			var out []string
			var quit bool
			for _, in := range tt.steps {
				out, quit = m.Update(in)
			}
			if quit != tt.quit {
				t.Errorf("quit = %v, want %v", quit, tt.quit)
			}
			for _, w := range tt.want {
				if !has(out, w) {
					t.Errorf("output lacks %q:\n%s", w, strings.Join(out, "\n"))
				}
			}
			for _, w := range tt.not {
				if has(out, w) {
					t.Errorf("output has %q:\n%s", w, strings.Join(out, "\n"))
				}
			}
			if len(m.stack) != tt.depth {
				t.Errorf("stack depth = %d, want %d", len(m.stack), tt.depth)
			}
		})
	}
}

func TestBrowseSourceErrorStays(t *testing.T) {
	f := newFake()
	m := newModel(f, 0)
	f.failing = true
	for _, in := range []string{"/acme", "ls"} {
		if out, _ := m.Update(in); !reflect.DeepEqual(out, []string{"error: db down"}) {
			t.Errorf("%s: %v", in, out)
		}
	}
	if len(m.stack) != 1 {
		t.Errorf("stack depth = %d, want 1", len(m.stack))
	}
}

func TestBrowsePaging(t *testing.T) {
	f := newFake()
	var body []string
	for i := 1; i <= 10; i++ {
		body = append(body, fmt.Sprintf("line %d", i))
	}
	f.pages["notes/x"] = browsePage{"x", strings.Join(body, "\n")}
	m := newModel(f, 6) // 5 lines and the prompt
	out, _ := m.Update("3")
	// the title line and the body make 11 lines: 5, 5, 1
	if len(out) != 6 || out[0] != "x (notes/x)" || out[4] != "line 4" || !strings.Contains(out[5], "6 more lines") {
		t.Fatalf("first page: %q", out)
	}
	out, _ = m.Update("")
	if len(out) != 6 || out[0] != "line 5" || out[4] != "line 9" || !strings.Contains(out[5], "1 more lines") {
		t.Fatalf("second page: %q", out)
	}
	out, _ = m.Update("")
	if !reflect.DeepEqual(out, []string{"line 10"}) {
		t.Fatalf("last page: %q", out)
	}
	if out, _ = m.Update(""); out != nil {
		t.Errorf("empty input at the end of the output: %q", out)
	}

	// a command drops what was left of the last output
	m.Update("..")
	m.Update("3")
	m.Update("?")
	if out, _ = m.Update(""); out != nil {
		t.Errorf("empty input after another command: %q", out)
	}

	// back to a long page shows its first page again
	m.Update("..")
	m.Update("3")
	m.Update("s")
	out, _ = m.Update("..")
	if out[0] != "x (notes/x)" {
		t.Errorf("back to the long page: %q", out)
	}
}

func TestBrowsePagingOff(t *testing.T) {
	f := newFake()
	f.pages["notes/x"] = browsePage{"x", strings.Repeat("l\n", 100)}
	for _, h := range []int{0, 2} {
		m := newModel(f, h)
		if out, _ := m.Update("3"); len(out) != 102 {
			t.Errorf("height %d: %d lines, want 102", h, len(out))
		}
	}
}
