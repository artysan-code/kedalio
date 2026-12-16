package ui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"kedalio/protocol"
)

// maxGraph is the most nodes the Map takes: what the core answers with when no limit is given. More are cut to the best linked.
const maxGraph = 5000

// maxLinks is the most links accepted: a bound on what one answer makes the page hold and send on.
const maxLinks = 200000

// GNode is a page of the graph of the whole memory: its path, title, day of the last change and number of links.
type GNode struct {
	Path, Title, Updated string
	Degree               int
}

// GraphData is the whole memory as a graph: one node per page, links as pairs of indexes into Nodes.
type GraphData struct {
	Nodes []GNode
	Links [][2]int
	Total int
	More  bool
}

// Graph reads the graph of the whole memory (memory_list what=graph, the owner's own reading): one compact answer, no
// text of any page. What does not fit the contract is an error, never a guess; a link to a node that is not there, to
// itself or a second time is left out.
func (r *Reader) Graph(ctx context.Context, folder string) (*GraphData, error) {
	if !r.Caps.Graph {
		return nil, ErrTooOld
	}
	if len(folder) > maxPath {
		return nil, errors.New("folder too long")
	}
	var raw struct {
		Nodes [][]any `json:"nodes"`
		Links [][]int `json:"links"`
		Total int     `json:"total"`
		More  bool    `json:"more"`
	}
	if err := r.get(ctx, "memory_list", protocol.MemoryList{What: "graph", Folder: folder}, &raw); err != nil {
		return nil, err
	}
	bad := func(why string) error {
		return fmt.Errorf("the core's answer to the graph is not what this page expects: %s", why)
	}
	if len(raw.Nodes) > maxGraph*4 {
		return nil, bad("too many nodes")
	}
	if len(raw.Links) > maxLinks {
		return nil, errors.New("the answer is too large for this page")
	}
	all := make([]GNode, 0, len(raw.Nodes))
	for _, row := range raw.Nodes {
		if len(row) != 4 {
			return nil, bad("a node is not [path, title, day, degree]")
		}
		p, ok1 := row[0].(string)
		t, ok2 := row[1].(string)
		u, ok3 := row[2].(string)
		d, ok4 := row[3].(float64)
		if !ok1 || !ok2 || !ok3 || !ok4 || checkPath(p) != nil || d < 0 || d > 1e6 {
			return nil, bad("a node has the wrong kind of value")
		}
		all = append(all, GNode{Path: p, Title: clipText(strings.TrimSpace(t), 200), Updated: clipText(u, 32), Degree: int(d)})
	}
	// the saved views are the core's own pages, not the owner's: they are not on the Map, in its list or in its counts
	keep := make([]int, 0, len(all)) // indexes into all, in the core's order
	for i, n := range all {
		if !isSystemPage(n.Path) {
			keep = append(keep, i)
		}
	}
	total := max(raw.Total-(len(all)-len(keep)), len(keep))
	more := raw.More
	// more pages than the Map takes: the best linked stay (a stable sort keeps the core's order among equals)
	if len(keep) > maxGraph {
		sort.SliceStable(keep, func(a, b int) bool { return all[keep[a]].Degree > all[keep[b]].Degree })
		keep = keep[:maxGraph]
		sort.Ints(keep)
		more = true
	}
	g := &GraphData{Nodes: make([]GNode, len(keep)), Total: total, More: more}
	newIdx := make(map[int]int, len(keep))
	for k, i := range keep {
		g.Nodes[k] = all[i]
		newIdx[i] = k
	}
	seen := make(map[[2]int]bool, len(raw.Links))
	for _, l := range raw.Links {
		if len(l) != 2 || l[0] == l[1] || l[0] < 0 || l[1] < 0 || l[0] >= len(all) || l[1] >= len(all) {
			continue
		}
		a, ok1 := newIdx[l[0]]
		b, ok2 := newIdx[l[1]]
		if !ok1 || !ok2 {
			continue // an end that is not on the Map
		}
		k := [2]int{a, b}
		if !seen[k] {
			seen[k] = true
			g.Links = append(g.Links, k)
		}
	}
	return g, nil
}

// isSystemPage is a page the core keeps for itself: its saved views (views/<name>.md).
func isSystemPage(path string) bool { return strings.HasPrefix(path, "views/") }

// clipText cuts a string to n characters, never in the middle of one.
func clipText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// rowsOf is the nodes as the compact rows the browser reads: the same shape as the core's, so nothing is renamed twice.
func (g *GraphData) rowsOf() [][4]any {
	out := make([][4]any, len(g.Nodes))
	for i, n := range g.Nodes {
		out[i] = [4]any{n.Path, n.Title, n.Updated, n.Degree}
	}
	return out
}
