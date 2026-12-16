package memory

import (
	"context"
	"sort"
	"strings"
)

// LinkNode is a page of the link map: no text, only what a map draws.
type LinkNode struct {
	Path, Title string
	// Updated is the day of the last change, YYYY-MM-DD.
	Updated string
	// Degree is the links shown that start or end here.
	Degree int
}

// LinkMap is the memory as a graph for a map: pages and their resolved links, as indexes into Nodes.
type LinkMap struct {
	Nodes []LinkNode
	// Links are [from, to] pairs, each once, resolved, none to the page itself.
	Links [][2]int
	// Total is the pages under the folder, whatever the limit kept.
	Total int
	// More is true when the limit left pages out (the least linked ones go).
	More bool
}

// LinkMap reads the live pages under a folder (tasks and their logs left out, as List does) and the link table in one
// pass each, never a page's text apart from the aka lines the resolver needs. Over limit, the most linked pages stay
// (then the newest, then by path); the nodes come sorted by path so the answer is stable.
func (s *Store) LinkMap(ctx context.Context, prefix string, limit int) (*LinkMap, error) {
	resolve, err := s.resolver(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `select path, title, updated from docs where deleted = 0 and path like ? escape '\'
		and path not like 'tasks/%' order by path`, likePrefix(prefix))
	if err != nil {
		return nil, err
	}
	var nodes []LinkNode
	at := map[string]int{}
	for rows.Next() {
		var n LinkNode
		if err := rows.Scan(&n.Path, &n.Title, &n.Updated); err != nil {
			rows.Close()
			return nil, err
		}
		n.Updated = n.Updated[:min(10, len(n.Updated))]
		at[n.Path] = len(nodes)
		nodes = append(nodes, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	lrows, err := s.db.QueryContext(ctx, "select src, dst from links where src like ? escape '\\'", likePrefix(prefix))
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	seen := map[[2]int]bool{}
	var links [][2]int
	resolved := map[string]int{}
	for lrows.Next() {
		var src, dst string
		if err := lrows.Scan(&src, &dst); err != nil {
			return nil, err
		}
		from, ok := at[src]
		if !ok {
			continue
		}
		to, ok := resolved[dst]
		if !ok {
			to = -1
			if p := resolve(dst); p != "" {
				if i, in := at[p]; in {
					to = i
				}
			}
			resolved[dst] = to
		}
		if to < 0 || to == from || seen[[2]int{from, to}] {
			continue
		}
		seen[[2]int{from, to}] = true
		links = append(links, [2]int{from, to})
	}
	if err := lrows.Err(); err != nil {
		return nil, err
	}

	m := &LinkMap{Total: len(nodes)}
	keep := make([]int, len(nodes))
	for i := range keep {
		keep[i] = i
	}
	if limit > 0 && len(nodes) > limit {
		deg := make([]int, len(nodes))
		for _, l := range links {
			deg[l[0]]++
			deg[l[1]]++
		}
		sort.SliceStable(keep, func(a, b int) bool {
			x, y := keep[a], keep[b]
			if deg[x] != deg[y] {
				return deg[x] > deg[y]
			}
			if nodes[x].Updated != nodes[y].Updated {
				return nodes[x].Updated > nodes[y].Updated
			}
			return strings.Compare(nodes[x].Path, nodes[y].Path) < 0
		})
		keep = keep[:limit]
		sort.Ints(keep) // the nodes were read by path: index order is path order
		m.More = true
	}
	newAt := make(map[int]int, len(keep))
	for k, i := range keep {
		newAt[i] = k
		m.Nodes = append(m.Nodes, nodes[i])
	}
	sort.Slice(links, func(a, b int) bool {
		if links[a][0] != links[b][0] {
			return links[a][0] < links[b][0]
		}
		return links[a][1] < links[b][1]
	})
	for _, l := range links {
		f, okf := newAt[l[0]]
		t, okt := newAt[l[1]]
		if okf && okt {
			m.Links = append(m.Links, [2]int{f, t})
			m.Nodes[f].Degree++
			m.Nodes[t].Degree++
		}
	}
	return m, nil
}
