package ui

import (
	"fmt"
	"math"
	"net/url"
	"strings"
)

// The neighbours as a drawing: the page in the middle, what it links to on the right, what links to it on the left,
// the related ones above and below, each edge with the name of the tie when it has one. Every node is a link (a real
// <a> in the SVG, so the keyboard reaches it) that moves the drawing to that page. The list stays under it.

const (
	graphW, graphH = 840, 540
	maxPerSide     = 6
)

type gnode struct {
	X, Y, W, H float64
	Label      string
	Full       string
	Href       string // moves the drawing to this page; empty for a page that does not exist
	Aria       string
	Center     bool
	Missing    bool
	Kind       string // out, back, related
	Mark       string // the logo symbol, on the middle node
}

type gedge struct {
	D          string
	LX, LY     float64
	Label      string
	Kind       string
	Arrow      bool
	ArrowStart bool
}

type glabel struct {
	X, Y float64
	Text string
}

type graph struct {
	W, H   int
	Nodes  []gnode
	Edges  []gedge
	Labels []glabel
	More   int
}

// the symbol of the logo, in the page's own files
const symbolPath = "/static/symbol-small.svg"

func (n gnode) Left() float64  { return n.X - n.W/2 }
func (n gnode) Top() float64   { return n.Y - n.H/2 }
func (n gnode) TextY() float64 { return n.Y + 5 }
func (n gnode) TextX() float64 {
	if n.Center {
		return n.X + 16
	}
	return n.X
}
func (n gnode) ImgX() float64 { return n.Left() + 12 }
func (n gnode) ImgY() float64 { return n.Y - 14 }

// clip is where the line from (x, y), the middle of a box w by h, toward (tx, ty) leaves the box.
func clip(x, y, w, h, tx, ty float64) (float64, float64) {
	dx, dy := tx-x, ty-y
	if dx == 0 && dy == 0 {
		return x, y
	}
	t := math.Inf(1)
	if dx != 0 {
		t = math.Min(t, (w/2+3)/math.Abs(dx))
	}
	if dy != 0 {
		t = math.Min(t, (h/2+3)/math.Abs(dy))
	}
	return x + dx*t, y + dy*t
}

type neighbour struct {
	Link
	kind string
}

func ellipsize(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func nodeW(label string) float64 { return math.Max(72, float64(len([]rune(label)))*7.6+28) }

// buildGraph lays out a page's neighbours.
func buildGraph(l *loc, base string, p *Page) graph {
	g := graph{W: graphW, H: graphH}
	cx, cy := float64(graphW)/2, float64(graphH)/2
	title := p.Title
	if title == "" {
		title = prettyPath(p.Path)
	}
	center := gnode{X: cx, Y: cy, W: nodeW(ellipsize(title, 26)) + 28, H: 52, Label: ellipsize(title, 26), Full: title, Center: true,
		Href: base + "/page?path=" + url.QueryEscape(p.Path), Aria: l.T("nb.open") + ": " + title, Mark: base + symbolPath}

	// one node per page, whatever the number of ties: the first tie names it
	var all []neighbour
	seen := map[string]int{}
	add := func(ls []Link, kind string) {
		for _, x := range ls {
			key := x.Path
			if key == "" {
				key = "?" + x.Target
			}
			if key == p.Path || key == "" {
				continue
			}
			if i, ok := seen[key]; ok {
				if all[i].Rel == "" {
					all[i].Rel = x.Rel
				}
				continue
			}
			seen[key] = len(all)
			all = append(all, neighbour{x, kind})
		}
	}
	add(p.Out, "out")
	add(p.Back, "back")
	add(p.Rel, "related")

	var sides = map[string][]neighbour{}
	for _, n := range all {
		if len(sides[n.kind]) < maxPerSide {
			sides[n.kind] = append(sides[n.kind], n)
		} else {
			g.More++
		}
	}
	rx, ry := 300.0, 190.0
	place := func(ns []neighbour, centre float64, span float64) {
		for i, n := range ns {
			a := centre
			if len(ns) > 1 {
				a = centre - span/2 + span*float64(i)/float64(len(ns)-1)
			}
			x, y := cx+rx*math.Cos(a), cy+ry*math.Sin(a)
			label := n.Path
			if label != "" {
				label = prettyPath(label)
			} else {
				label = n.Target
			}
			node := gnode{X: x, Y: y, H: 40, Label: ellipsize(label, 24), Full: label, Kind: n.kind, Missing: n.Path == ""}
			node.W = nodeW(node.Label)
			if n.Path != "" {
				node.Href = base + "/neighbors?path=" + url.QueryEscape(n.Path)
				node.Aria = l.T("nb.move", label)
			}
			g.Nodes = append(g.Nodes, node)
			e := gedge{Kind: n.kind, Label: n.Rel, Arrow: true}
			// the edge leaves one box and meets the other at its side, curved a little
			sx, sy := clip(cx, cy, center.W, center.H, x, y)
			ex, ey := clip(x, y, node.W, node.H, cx, cy)
			mx, my := (sx+ex)/2-(ey-sy)*0.08, (sy+ey)/2+(ex-sx)*0.08
			e.D = fmt.Sprintf("M%.1f %.1f Q%.1f %.1f %.1f %.1f", sx, sy, mx, my, ex, ey)
			if n.kind == "back" {
				e.D = fmt.Sprintf("M%.1f %.1f Q%.1f %.1f %.1f %.1f", ex, ey, mx, my, sx, sy)
			}
			if n.kind == "related" {
				e.Arrow = false
			}
			if n.Rel != "" {
				g.Labels = append(g.Labels, glabel{X: (sx + 2*mx + ex) / 4, Y: (sy+2*my+ey)/4 - 6, Text: ellipsize(n.Rel, 22)})
			}
			g.Edges = append(g.Edges, e)
		}
	}
	place(sides["out"], 0, 1.1)
	place(sides["back"], math.Pi, 1.1)
	rel := sides["related"]
	half := (len(rel) + 1) / 2
	place(rel[:half], -math.Pi/2, 1.3)
	place(rel[half:], math.Pi/2, 1.3)
	g.Nodes = append(g.Nodes, center)
	return g
}

// nodeLabel is the name a screen reader gets for a node of the drawing.
func (n gnode) NodeName() string {
	if n.Aria != "" {
		return n.Aria
	}
	return strings.TrimSpace(n.Full)
}
