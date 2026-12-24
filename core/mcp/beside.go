package mcp

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"kedalio/core/clip"
)

// A fact that replaces another is remembered as one line more, and the page then says both. Which of the two holds is
// the writer's to say: the answer shows what the page said about the same thing, while the writer still knows.

const (
	besideMax   = 3   // lines shown
	besideChars = 160 // of each
	// besideCommon is in how many of the page's lines a word may be and still say what a line is about
	besideCommon = 3
	stemLetters  = 5
)

var (
	plainWord = regexp.MustCompile(`\p{L}+`)
	datedTail = regexp.MustCompile(`\s*\(\d{4}-\d{2}-\d{2}\)$`)
)

// fillers are the long words that are in any sentence, in the languages of most databases.
var fillers = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`that this with from have been will would about when where which there their they them then than also because into over only just more most very still after before since while
		della delle degli dello dalla dalle nella nelle sulla sulle come sono anche perche quando dove quale questo questa questi queste quello quella solo dopo prima ancora essere stato stata hanno fatto ogni
		para como pero esta este esto desde cuando donde porque tambien pour avec dans mais plus cette sont nach auch wird sind eine einen nicht`) {
		out[stem(w)] = true
	}
	return out
}()

func stem(w string) string {
	if utf8.RuneCountInString(w) > stemLetters {
		return string([]rune(w)[:stemLetters])
	}
	return w
}

// stems are the words of a line that say what it is about: four letters or more, cut to what an ending does not change.
func stems(line string) map[string]bool {
	out := map[string]bool{}
	for _, w := range plainWord.FindAllString(fold(line), -1) {
		if utf8.RuneCountInString(w) > 3 && !fillers[stem(w)] {
			out[stem(w)] = true
		}
	}
	return out
}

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
