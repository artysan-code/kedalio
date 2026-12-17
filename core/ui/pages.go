package ui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// pagesLimit is how many pages the screen lists: the newest ones, as many as the core's own list allows at most.
const pagesLimit = 200

// neverChecked stands for the days since a page that was never checked: older than any real one.
const neverChecked = 100000

// readGraph is the graph of the memory, whose degree is «Most linked». It goes through the server's own cache (the Map's),
// so the list and the Map do not each read it. It is a variable so a test can stand in for a core that answers it.
var readGraph = func(ctx context.Context, s *Server, rd *Reader, folder string) (*GraphData, error) {
	return s.graph(ctx, rd, folder)
}

// pageRow is one page of the list, with what the script needs to order it (the markup carries it as data-* attributes).
type pageRow struct {
	Path, Title, Area, Updated, When string
	Degree                           int
	Due                              string // "", "expired" or "check"
	DueRank                          int
}

// pagesView is what the «Pages» screen draws: the list of pages, which a gesture reorders without a new request. The
// server's own order is the most recent first, and it is what shows without the script.
type pagesView struct {
	Rows                                          []pageRow
	DegreeOff, DueOff                             bool
	DegreeNote, DueNote                           string
	More                                          bool
	HasDegree, HasDue                             bool
	GroupExpired, GroupLong, GroupRest, GroupNone string
}

// areaOf is the folders of a page said as people say them («Casa / Orto»); empty for a page at the root.
func areaOf(path string) string {
	i := strings.LastIndex(path, "/")
	if i <= 0 {
		return ""
	}
	var parts []string
	for _, seg := range strings.Split(path[:i], "/") {
		parts = append(parts, prettyPath(seg))
	}
	return strings.Join(parts, " / ")
}

// dueRank orders what is due, the most urgent first: days is how long past its date (expired) or since it was checked.
// Pages past their date come before all the others.
func dueRank(kind string, days int) int {
	if kind == "expired" {
		return -days
	}
	return 1_000_000 - days
}

// pagesFill is the «Pages» screen. The list is the one thing it needs; «Most linked» and «To check again» each read on
// their own, and one that cannot be had is switched off with its reason, the list still showing.
func (s *Server) pagesFill(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	l := v.L
	f, err := rd.Recent(ctx, "", pagesLimit)
	if err != nil {
		return err
	}
	pv := &v.Pages
	pv.GroupExpired, pv.GroupLong, pv.GroupRest, pv.GroupNone = l.T("sort.expired"), l.T("sort.long"), l.T("sort.rest"), l.T("sort.noarea")
	for _, x := range f {
		if x.Path == "" || isSystemPage(x.Path) {
			continue
		}
		pv.Rows = append(pv.Rows, pageRow{Path: x.Path, Title: x.Title, Area: areaOf(x.Path), Updated: x.Updated, When: l.Stamp(x.Updated)})
	}
	if len(pv.Rows) == 0 {
		v.Status, v.Message = stEmpty, l.T("state.pages.empty")
		return nil
	}
	pv.More = len(f) >= pagesLimit

	degree := map[string]int{}
	switch g, err := readGraph(ctx, s, rd, ""); {
	case err == nil && g.More:
		// the graph is cut: a page beyond the cut would show 0 links, which is false
		pv.DegreeOff, pv.DegreeNote = true, l.T("sort.degree.part")
	case err == nil:
		for _, n := range g.Nodes {
			degree[n.Path] = n.Degree
		}
		pv.HasDegree = true
	case errors.Is(err, ErrTooOld):
		pv.DegreeOff, pv.DegreeNote = true, l.T("sort.degree.old")
	case errors.Is(err, ErrNeedsFull):
		pv.DegreeOff, pv.DegreeNote = true, l.T("sort.degree.full")
	default:
		pv.DegreeOff, pv.DegreeNote = true, l.T("sort.degree.na")
	}

	type dueInfo struct {
		kind string
		rank int
	}
	due := map[string]dueInfo{}
	switch d, err := rd.Due(ctx, ""); {
	case err == nil:
		for _, e := range d.Expired {
			days := 0
			if t, err := time.Parse("2006-01-02", e.Until); err == nil {
				days = max(0, int(l.now.Sub(t).Hours()/24))
			}
			due[e.Path] = dueInfo{"expired", dueRank("expired", days)}
		}
		for _, e := range d.ToCheck {
			days := e.Days
			if e.Checked == "" {
				days = neverChecked
			}
			due[e.Path] = dueInfo{"check", dueRank("check", days)}
		}
		pv.HasDue = true
	case errors.Is(err, ErrTooOld):
		pv.DueOff, pv.DueNote = true, l.T("sort.due.old")
	default:
		pv.DueOff, pv.DueNote = true, l.T("sort.due.na")
	}
	for i := range pv.Rows {
		row := &pv.Rows[i]
		row.Degree = degree[row.Path]
		if d, ok := due[row.Path]; ok {
			row.Due, row.DueRank = d.kind, d.rank
		}
	}
	return nil
}
