package ui

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// graphTTL is how long a graph read is kept: the page and its data are one opening, and a reload is not a new reading
// (every read of the core is a line of its log).
const graphTTL = 20 * time.Second

type cachedGraph struct {
	at time.Time
	g  *GraphData
}

// graphCache holds the last whole-memory graph per server; a folder is always read again.
var graphCache sync.Map // *Server → cachedGraph

// graph is the graph of the whole memory, or of a folder; the whole one is read at most once per graphTTL.
func (s *Server) graph(ctx context.Context, rd *Reader, folder string) (*GraphData, error) {
	if folder == "" {
		if c, ok := graphCache.Load(s); ok && s.now().Sub(c.(cachedGraph).at) < graphTTL {
			return c.(cachedGraph).g, nil
		}
	}
	g, err := rd.Graph(ctx, folder)
	if err == nil && folder == "" {
		graphCache.Store(s, cachedGraph{s.now(), g})
	}
	return g, err
}

// folderParam is the folder a request names: a short path, or nothing.
func folderParam(r *http.Request) string {
	f := strings.Trim(r.URL.Query().Get("folder"), "/")
	if len(f) > maxPath || strings.ContainsAny(f, "\x00\r\n") {
		return ""
	}
	return f
}

type mapLink struct{ Href, Title string }

// mapArea is a folder of the memory with its count and its best-linked pages, for the list equivalent.
type mapArea struct {
	Key, Label string
	N          int
	Top        []mapLink
}

type mapWord struct{ K, V string }

// mapView is what the «Map» screen draws around its canvas: the list equivalent, the areas, the words the script needs.
type mapView struct {
	Has, NoLinks, More bool
	Pages, Areas, Link int
	Desc, MoreText     string
	Folder             string
	AreaList           []mapArea
	Words              []mapWord
}

// mapAreaOf is the first folder of a path: the area a page belongs to ("" for a page at the top).
func mapAreaOf(path string) string {
	if i := strings.Index(path, "/"); i > 0 {
		return path[:i]
	}
	return ""
}

// mapFill is the «Map» screen: the whole memory in one view. The drawing is the script's; this is the frame, the
// words, and the same pages as a list with real links.
func (s *Server) mapFill(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	folder := folderParam(r)
	g, err := s.graph(ctx, rd, folder)
	if err != nil {
		return err
	}
	if len(g.Nodes) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("map.state.empty")
		return nil
	}
	m := &v.Map
	m.Has, m.Folder, m.Pages, m.Link = true, folder, len(g.Nodes), len(g.Links)
	m.NoLinks = len(g.Links) == 0
	if g.More {
		m.More, m.MoreText = true, v.L.T("map.more", len(g.Nodes), g.Total)
	}
	by := map[string]*mapArea{}
	order := []*mapArea{}
	var pageOf []int
	for i := range g.Nodes {
		pageOf = append(pageOf, i)
	}
	sort.SliceStable(pageOf, func(a, b int) bool { return g.Nodes[pageOf[a]].Degree > g.Nodes[pageOf[b]].Degree })
	for _, i := range pageOf {
		n := g.Nodes[i]
		k := mapAreaOf(n.Path)
		a := by[k]
		if a == nil {
			label := v.L.T("map.area.root")
			if k != "" {
				label = prettyPath(k + ".md")
			}
			a = &mapArea{Key: k, Label: label}
			by[k] = a
			order = append(order, a)
		}
		a.N++
		if len(a.Top) < 8 {
			t := n.Title
			if t == "" {
				t = prettyPath(n.Path)
			}
			a.Top = append(a.Top, mapLink{Href: s.base + "/page?path=" + url.QueryEscape(n.Path), Title: t})
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return order[a].N > order[b].N })
	for _, a := range order {
		m.AreaList = append(m.AreaList, *a)
	}
	m.Areas = len(order)
	m.Desc = v.L.T("map.desc", m.Pages, m.Areas, m.Link)
	for _, k := range mapJSKeys {
		m.Words = append(m.Words, mapWord{k, v.L.T(k)})
	}
	return nil
}

// mapData is the graph or, with q, the pages a search finds: one compact JSON answer with the screens' status words.
func (s *Server) mapData(w http.ResponseWriter, r *http.Request) {
	s.jsonScreen(func(ctx context.Context, rd *Reader, r *http.Request) (map[string]any, string, error) {
		if q, ok := r.URL.Query()["q"]; ok {
			f, err := rd.Search(ctx, firstOf(q), 50)
			if err != nil {
				return nil, "", err
			}
			hits := []string{}
			for _, x := range f {
				if x.Path != "" {
					hits = append(hits, x.Path)
				}
			}
			return map[string]any{"hits": hits}, "", nil
		}
		g, err := s.graph(ctx, rd, folderParam(r))
		if err != nil {
			return nil, "", err
		}
		links := make([][2]int, len(g.Links))
		copy(links, g.Links)
		empty := ""
		if len(g.Nodes) == 0 {
			empty = "empty"
		}
		return map[string]any{"nodes": g.rowsOf(), "links": links, "total": g.Total, "more": g.More}, empty, nil
	})(w, r)
}

func firstOf(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// mapEvent is a page an assistant just read or wrote.
type mapEvent struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // "read" or "write"
	By   string `json:"by"`
	At   int64  `json:"at"`
	Text string `json:"text"` // the sentence, for a screen reader
}

// mapEvents is the pages the assistants just read or wrote, for the live pulse, since a cursor. The cursor is the
// newest second seen; what happened in that very second comes again and the script keeps what it has already shown.
// The first answer (no cursor) is only where things stand: the past does not pulse.
func (s *Server) mapEvents(w http.ResponseWriter, r *http.Request) {
	s.jsonScreen(func(ctx context.Context, rd *Reader, r *http.Request) (map[string]any, string, error) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		if since < 0 {
			since = 0
		}
		rows, err := rd.Activity(ctx, maxLimit)
		if err != nil {
			return nil, "", err
		}
		g, err := s.graph(ctx, rd, "")
		if err != nil {
			return nil, "", err
		}
		onMap := make(map[string]bool, len(g.Nodes))
		for _, n := range g.Nodes {
			onMap[n.Path] = true
		}
		l := s.loc(Snapshot{Reader: rd})
		titles := s.titles(ctx, rd)
		title := func(p string) string {
			if t := titles[p]; t != "" {
				return t
			}
			return prettyPath(p)
		}
		cursor := since
		events := []mapEvent{}
		seen := map[string]bool{}
		for _, a := range rows {
			at, err := time.Parse(time.RFC3339, a.At)
			if err != nil {
				continue
			}
			ts := at.Unix()
			cursor = max(cursor, ts)
			kind := ""
			switch a.Tool {
			case "memory_read":
				kind = "read"
			case "memory_write", "memory_delete":
				kind = "write"
			}
			if since == 0 || ts < since || kind == "" || a.Outcome == "refused" || a.Outcome == "error" || a.Outcome == "failed" || strings.HasPrefix(a.By, "oauth:Kedalio page") {
				continue
			}
			// Locally every sign-in is the owner, so the author is «you» and a read made by this page itself (a click on
			// «Open the page») is told from other readers only where the core names it (the filter above). Accepted: no
			// other filter is invented.
			who, _ := whoIs(l, a.By)
			var text strings.Builder
			for _, p := range sentence(l, s.base, a, title) {
				text.WriteString(p.Text)
			}
			for _, p := range a.Paths {
				if !onMap[p] {
					continue // a page the map does not draw has nothing to pulse (and its path is not sent)
				}
				if k := kind + "|" + p + "|" + a.At + "|" + a.By; !seen[k] && len(events) < 50 {
					seen[k] = true
					events = append(events, mapEvent{Path: p, Kind: kind, By: who, At: ts, Text: text.String()})
				}
			}
		}
		return map[string]any{"cursor": cursor, "events": events}, "", nil
	})(w, r)
}
