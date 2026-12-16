package ui

import "context"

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

// Graph reads the graph of the whole memory (memory_list what=graph, the owner's own reading). To be filled.
func (r *Reader) Graph(ctx context.Context, folder string) (*GraphData, error) {
	return nil, ErrTooOld
}
