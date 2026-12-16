package mcp

import (
	"context"
	"strings"
)

// graphMax is how many pages memory_list what=graph answers with when no limit is given; a limit (at most 1000, as for
// every listing) lowers it.
const graphMax = 5000

// listGraph is memory_list what=graph: the memory as a map draws it, in one compact answer. Pages are
// [path, title, day, links], the links are [from, to] indexes into the pages, so a thousand pages are about 100 KB. No
// page text. For the owner and any local OAuth client, read scope included: it shows nothing a read-scope client cannot
// already read page by page. Refused to cloud clients, the upkeep and named tokens, before any data is read. (The
// activity log stays the owner's full-scope reading.)
func (s *Server) listGraph(ctx context.Context, folder string, limit int) (any, error) {
	if !s.policyOf(ctx).readsGraph() {
		return nil, refusal("what", "graph is the owner's reading, not for this client", "leave it to the owner's own client")
	}
	if limit <= 0 {
		limit = graphMax
	}
	prefix := strings.Trim(folder, "/")
	if prefix != "" {
		prefix += "/"
	}
	m, err := s.cfg.Memory.LinkMap(ctx, prefix, min(limit, graphMax))
	if err != nil {
		return nil, err
	}
	nodes := make([][]any, len(m.Nodes))
	for i, n := range m.Nodes {
		nodes[i] = []any{n.Path, n.Title, n.Updated, n.Degree}
	}
	links := m.Links
	if links == nil {
		links = [][2]int{}
	}
	return map[string]any{"nodes": nodes, "links": links, "total": m.Total, "more": m.More}, nil
}
