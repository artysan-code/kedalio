package mcp

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/clip"
)

// A fact that replaces another is remembered as one line more, and the page then says both. Which of the two holds is
// the writer's to say: the answer shows what the page said about the same thing, while the writer still knows.

const (
	besideMax   = 3   // lines shown
	besideChars = 160 // of each
	// besideCommon is in how many of the page's lines a word may be and still say what a line is about
	besideCommon = 3
)

var datedTail = regexp.MustCompile(`\s*\(\d{4}-\d{2}-\d{2}\)$`)

// beside is the lines of a page that share with a new one a word few of the page's lines have, the closest first. The
// words of the page's title are what every line of it is about.
func beside(body, title, said string) []string {
	about := stems(title)
	var lines []string
	var words []map[string]bool
	in := map[string]int{}
	for _, l := range strings.Split(withoutFront(body), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		ws := stems(l)
		lines, words = append(lines, l), append(words, ws)
		for w := range ws {
			in[w]++
		}
	}
	type hit struct {
		line  string
		score float64
	}
	var hits []hit
	mine := stems(said)
	for i, ws := range words {
		score := 0.0
		for w := range ws {
			if mine[w] && !about[w] && in[w] <= besideCommon {
				score += 1 / float64(in[w])
			}
		}
		if score > 0 {
			hits = append(hits, hit{clip.Words(datedTail.ReplaceAllString(strings.TrimPrefix(lines[i], "- "), ""), besideChars), score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	var out []string
	for _, h := range hits[:min(len(hits), besideMax)] {
		out = append(out, h.line)
	}
	return out
}
