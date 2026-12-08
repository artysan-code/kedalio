package main

import (
	"fmt"
	"strconv"
	"strings"
)

// The screen model of `kedalio-core browse`, the read-only terminal browser: a stack of screens and a one-line command
// parser. It does no I/O of its own (the source and the renderer are injected, the caller prints what Update returns), so
// every command and transition is a table test with a fake source.

// browseItem is a page in a list: a recent page, a search hit, a stats entry.
type browseItem struct {
	Path, Title string
}

// browsePage is a page's title and Markdown body (memory.Doc).
type browsePage struct {
	Title, Body string
}

// browseLink is an outgoing link: the target as written, the path it resolves to ("" if none) and its relation
// (memory.Link).
type browseLink struct {
	Target, Path, Rel string
}

// browseRelated is a page that names its relation to the one shown (memory.Related).
type browseRelated struct {
	From, Rel string
}

// browseLinks are a page's links both ways (memory.Links).
type browseLinks struct {
	Out     []browseLink
	Back    []string
	Related []browseRelated
}

// browseArea is one top folder in the stats (memory.AreaStat).
type browseArea struct {
	Area         string
	Pages, Words int
}

// browseStats is the memory in numbers (memory.Stats, without the weeks and kinds the browser does not show).
type browseStats struct {
	Pages, Words, Tasks int
	DatabaseBytes       int64
	Areas               []browseArea
	Largest             []browseItem
}

// browseFinding is one audit and the paths it names (memory.Finding).
type browseFinding struct {
	Name  string
	Count int
	Paths []string
	// More is set when Count is past the paths listed.
	More bool
}

// browseSource is what the model reads through; the command implements it over memory.Store and search.Index, a test
// with a fake. Plain structs, so no store type leaks into the model.
type browseSource interface {
	// List is the live pages under prefix, newest first (Store.List).
	List(prefix string, limit int) ([]browseItem, error)
	// Search is the pages that answer query, best first (Index.Search).
	Search(query string, limit int) ([]browseItem, error)
	// Page is one page (Store.Get).
	Page(path string) (browsePage, error)
	// Links are a page's links both ways (Store.Links).
	Links(path string) (browseLinks, error)
	// Stats is the memory in numbers (Store.Stats).
	Stats() (browseStats, error)
	// Audit is the findings of the audits (Store.Audit).
	Audit() ([]browseFinding, error)
}

// browseRenderer turns a page's Markdown into terminal lines of at most width columns (colored when color is set) and
// returns the [[...]] targets in order, which the lines show numbered.
type browseRenderer func(md string, width int, color bool) (lines []string, links []string)

const (
	browseListLimit = 50
	browseHelp      = "/query search | ls [prefix] list | N open item or link N | b backlinks | o forward links | s stats | a audit | .. back | ? help | q quit"
)

type browseKind int

const (
	screenHome browseKind = iota
	screenResults
	screenPage
	screenLinks
	screenStats
	screenAudit
)

// browseScreen is one level of the stack. items are what a number opens: a path, or for a page the link targets.
type browseScreen struct {
	kind  browseKind
	path  string // the page a page or links screen is about
	lines []string
	items []string
	// resolved maps a link target of a page to the path it resolves to; a target not in it is tried as a path.
	resolved map[string]string
}

// browseModel is the state of one browsing session.
type browseModel struct {
	Src    browseSource
	Render browseRenderer
	// Width and Height are the terminal's; a Height under 3 turns paging off.
	Width, Height int
	Color         bool

	stack []browseScreen
	// rest is the lines of the last output not yet shown; an empty input shows the next page of them.
	rest []string
}

// Start is the home screen: the help and the recent pages.
func (m *browseModel) Start() []string {
	m.stack = nil
	items, err := m.Src.List("", browseListLimit)
	lines := []string{"kedalio browse (read only)", browseHelp}
	s := browseScreen{kind: screenHome}
	if err != nil {
		lines = append(lines, "error: "+err.Error())
	} else if len(items) > 0 {
		lines = append(lines, "", "recent pages:")
		lines, s.items = appendItems(lines, nil, items)
	}
	s.lines = lines
	return m.push(s)
}

// Update runs one input line and returns what to print and whether to quit. An unknown command or a failure is one
// error line and leaves the screen as it was.
func (m *browseModel) Update(input string) (output []string, quit bool) {
	in := strings.TrimSpace(input)
	if in == "" {
		return m.more(), false
	}
	m.rest = nil
	switch {
	case in == "q" || in == "quit":
		return nil, true
	case in == "?":
		return m.paged([]string{browseHelp}), false
	case in == "..":
		if len(m.stack) <= 1 {
			return m.fail("already at the start"), false
		}
		m.stack = m.stack[:len(m.stack)-1]
		return m.paged(m.top().lines), false
	case strings.HasPrefix(in, "/"):
		return m.search(strings.TrimSpace(in[1:])), false
	case in == "ls" || strings.HasPrefix(in, "ls "):
		return m.list(strings.TrimSpace(strings.TrimPrefix(in, "ls"))), false
	case in == "b":
		return m.links(true), false
	case in == "o":
		return m.links(false), false
	case in == "s":
		return m.stats(), false
	case in == "a":
		return m.audit(), false
	}
	if n, err := strconv.Atoi(in); err == nil {
		return m.open(n), false
	}
	return m.fail("unknown command " + strconv.Quote(in) + " (? for help)"), false
}

func (m *browseModel) top() *browseScreen { return &m.stack[len(m.stack)-1] }

func (m *browseModel) fail(msg string) []string { return []string{"error: " + msg} }

func (m *browseModel) push(s browseScreen) []string {
	m.stack = append(m.stack, s)
	return m.paged(s.lines)
}

// paged shows the first Height-1 lines and keeps the rest for the next empty input; the last line of a cut page says so.
func (m *browseModel) paged(lines []string) []string {
	m.rest = nil
	if m.Height < 3 || len(lines) <= m.Height-1 {
		return lines
	}
	n := m.Height - 1
	m.rest = lines[n:]
	out := append([]string(nil), lines[:n]...)
	return append(out, m.moreLine())
}

func (m *browseModel) moreLine() string {
	return fmt.Sprintf("-- %d more lines, enter for the next page --", len(m.rest))
}

func (m *browseModel) more() []string {
	if len(m.rest) == 0 {
		return nil
	}
	rest := m.rest
	return m.paged(rest)
}

func appendItems(lines, items []string, in []browseItem) ([]string, []string) {
	for _, it := range in {
		items = append(items, it.Path)
		lines = append(lines, itemLine(len(items), it.Path, it.Title))
	}
	return lines, items
}

func itemLine(n int, path, title string) string {
	if title == "" || title == path {
		return fmt.Sprintf("%3d. %s", n, path)
	}
	return fmt.Sprintf("%3d. %s  %s", n, path, title)
}

func (m *browseModel) search(q string) []string {
	if q == "" {
		return m.fail("nothing to search for (/query)")
	}
	items, err := m.Src.Search(q, browseListLimit)
	if err != nil {
		return m.fail(err.Error())
	}
	return m.results(items, "no results for "+strconv.Quote(q), fmt.Sprintf("%d results for %s:", len(items), strconv.Quote(q)))
}

func (m *browseModel) list(prefix string) []string {
	items, err := m.Src.List(prefix, browseListLimit)
	if err != nil {
		return m.fail(err.Error())
	}
	return m.results(items, "no pages under "+strconv.Quote(prefix), fmt.Sprintf("%d pages under %s:", len(items), strconv.Quote(prefix)))
}

// results pushes a numbered list; an empty one is only a message, so the screen stays.
func (m *browseModel) results(items []browseItem, empty, head string) []string {
	if len(items) == 0 {
		return []string{empty}
	}
	lines, paths := appendItems([]string{head}, nil, items)
	return m.push(browseScreen{kind: screenResults, lines: lines, items: paths})
}

// open is N: item N of the list on screen, or link N of the page.
func (m *browseModel) open(n int) []string {
	s := m.top()
	if n < 1 || n > len(s.items) {
		if len(s.items) == 0 {
			return m.fail("nothing to open here")
		}
		return m.fail(fmt.Sprintf("%d is out of range (1-%d)", n, len(s.items)))
	}
	target := s.items[n-1]
	if p, ok := s.resolved[target]; ok && p != "" {
		target = p
	}
	return m.page(target)
}

func (m *browseModel) page(path string) []string {
	p, err := m.Src.Page(path)
	if err != nil {
		return m.fail(err.Error())
	}
	lines, targets := m.Render(p.Body, m.Width, m.Color)
	s := browseScreen{kind: screenPage, path: path, items: targets}
	s.lines = append([]string{p.Title + " (" + path + ")"}, lines...)
	// Links is only to resolve the targets; a page opens without it.
	if l, err := m.Src.Links(path); err == nil {
		s.resolved = map[string]string{}
		for _, o := range l.Out {
			s.resolved[o.Target] = o.Path
		}
	}
	return m.push(s)
}

// links shows a page's links, back (who links here) or forward (where it links and its relations), numbered so N opens one.
func (m *browseModel) links(back bool) []string {
	cur := m.top()
	if cur.kind != screenPage && cur.kind != screenLinks {
		return m.fail("open a page first")
	}
	l, err := m.Src.Links(cur.path)
	if err != nil {
		return m.fail(err.Error())
	}
	s := browseScreen{kind: screenLinks, path: cur.path}
	if back {
		s.lines = []string{"linked from " + cur.path + ":"}
		for i, p := range l.Back {
			s.items = append(s.items, p)
			s.lines = append(s.lines, itemLine(i+1, p, ""))
		}
		if len(l.Back) == 0 {
			return []string{"no page links to " + cur.path}
		}
		return m.push(s)
	}
	s.lines = []string{"links of " + cur.path + ":"}
	for _, o := range l.Out {
		p := o.Path
		if p == "" {
			p = o.Target
		}
		s.items = append(s.items, p)
		line := itemLine(len(s.items), o.Target, "")
		if o.Path == "" {
			line += "  (no such page)"
		} else if o.Path != o.Target {
			line += " -> " + o.Path
		}
		if o.Rel != "" {
			line += "  [" + o.Rel + "]"
		}
		s.lines = append(s.lines, line)
	}
	for _, r := range l.Related {
		s.items = append(s.items, r.From)
		s.lines = append(s.lines, itemLine(len(s.items), r.From, "")+"  ["+r.Rel+" this]")
	}
	if len(s.items) == 0 {
		return []string{cur.path + " links nowhere"}
	}
	return m.push(s)
}

func (m *browseModel) stats() []string {
	st, err := m.Src.Stats()
	if err != nil {
		return m.fail(err.Error())
	}
	lines := []string{
		fmt.Sprintf("%d pages, %d words, %d tasks, database %d bytes", st.Pages, st.Words, st.Tasks, st.DatabaseBytes),
		"areas:",
	}
	for _, a := range st.Areas {
		lines = append(lines, fmt.Sprintf("     %s: %d pages, %d words", a.Area, a.Pages, a.Words))
	}
	lines = append(lines, "longest pages:")
	lines, items := appendItems(lines, nil, st.Largest)
	return m.push(browseScreen{kind: screenStats, lines: lines, items: items})
}

func (m *browseModel) audit() []string {
	fs, err := m.Src.Audit()
	if err != nil {
		return m.fail(err.Error())
	}
	var lines, items []string
	for _, f := range fs {
		more := ""
		if f.More {
			more = " (more not listed)"
		}
		lines = append(lines, fmt.Sprintf("%s: %d%s", f.Name, f.Count, more))
		for _, p := range f.Paths {
			items = append(items, p)
			lines = append(lines, itemLine(len(items), p, ""))
		}
	}
	if len(lines) == 0 {
		lines = []string{"no audits"}
	}
	return m.push(browseScreen{kind: screenAudit, lines: lines, items: items})
}
