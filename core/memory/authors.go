package memory

import (
	"regexp"
	"strings"
	"time"

	"kedalio/core/frontmatter"
)

// AuthorsMaxRevisions is how many of a page's last revisions LineAuthors compares; an older page says so.
const AuthorsMaxRevisions = 200

// movedWithin is how long after the new page's first revision the old page's delete may come: a move writes the new
// page, then removes the old one, in one call.
const movedWithin = 10 * time.Second

// lcsCells is the most cells of the table the line diff fills for one pair of revisions; a bigger change falls back
// to matching equal lines in order, which still keeps a moved line's author.
const lcsCells = 4_000_000

// LineAuthor is one non-empty line of a page with the revision that introduced it in its present form.
type LineAuthor struct {
	Text string
	By   string
	Day  string // YYYY-MM-DD
	Rev  int
	// Path is the page the revision belongs to when the page was moved and this line comes from before the move.
	Path string
	// Unknown: the line is older than what could be read; Day is the first revision that shows it, so "unknown
	// before Day". By and Rev are empty.
	Unknown bool
}

// LineAuthorsResult is LineAuthors' answer.
type LineAuthorsResult struct {
	Lines []LineAuthor
	// Compared is the number of revisions read; More is true when the page has older ones that were not.
	Compared int
	More     bool
	// MovedFrom is the old path whose history was followed through a move; StartsAtMove is true when the page was
	// moved but the old one could not be recognised with certainty, so its history starts at the move.
	MovedFrom    string
	StartsAtMove bool
}

type origin struct {
	by, day, path string
	rev           int
	unknown       bool
}

type tagged struct {
	key, text string
	from      origin
}

// authorStep is one revision to replay; gap says that something between it and the one before is missing.
type authorStep struct {
	Revision
	gap bool
}

var (
	listMarkRe = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	spacesRe   = regexp.MustCompile(`\s+`)
)

// lineKey is what a line is compared by: its text without the list mark, the «(inferred)» mark and the spacing.
func lineKey(l string) string {
	l = strings.TrimSpace(WithoutInferred(l))
	l = listMarkRe.ReplaceAllString(l, "")
	return spacesRe.ReplaceAllString(strings.TrimSpace(l), " ")
}

func splitLines(body string) []tagged {
	var out []tagged
	for _, l := range strings.Split(frontmatter.Text(body), "\n") {
		l = strings.TrimSpace(l)
		if k := lineKey(l); k != "" {
			out = append(out, tagged{key: k, text: l})
		}
	}
	return out
}

// matchLines pairs lines of prev with lines of next that are the same in order (a longest common subsequence after
// the shared head and tail), returning for each next line its index in prev or -1.
func matchLines(prev, next []tagged) []int {
	m := make([]int, len(next))
	for i := range m {
		m[i] = -1
	}
	lo := 0
	for lo < len(prev) && lo < len(next) && prev[lo].key == next[lo].key {
		m[lo] = lo
		lo++
	}
	pe, ne := len(prev), len(next)
	for pe > lo && ne > lo && prev[pe-1].key == next[ne-1].key {
		pe--
		ne--
		m[ne] = pe
	}
	a, b := prev[lo:pe], next[lo:ne]
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > lcsCells {
		return m
	}
	// t[i][j] is the length of the common subsequence of a[i:] and b[j:]
	w := len(b) + 1
	t := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i].key == b[j].key {
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			} else {
				t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
			}
		}
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i].key == b[j].key:
			m[lo+j] = lo + i
			i++
			j++
		case t[(i+1)*w+j] >= t[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return m
}

// advance is the lines of the page after one more revision: a line that is still there (in order, or moved) keeps its
// origin, a new one gets the revision's, or "unknown before" when the revision cannot say (a gap before it).
func advance(prev []tagged, body string, fresh origin, gap bool) []tagged {
	next := splitLines(body)
	m := matchLines(prev, next)
	used := make([]bool, len(prev))
	for _, i := range m {
		if i >= 0 {
			used[i] = true
		}
	}
	// lines that left in this step, by key: a line that came back elsewhere in the page is a move
	pool := map[string][]int{}
	for i, p := range prev {
		if !used[i] {
			pool[p.key] = append(pool[p.key], i)
		}
	}
	for j := range next {
		switch {
		case m[j] >= 0:
			next[j].from = prev[m[j]].from
		case len(pool[next[j].key]) > 0:
			q := pool[next[j].key]
			next[j].from = prev[q[0]].from
			pool[next[j].key] = q[1:]
		case gap:
			next[j].from = origin{day: fresh.day, path: fresh.path, unknown: true}
		default:
			next[j].from = fresh
		}
	}
	return next
}

// blameSteps replays the revisions, oldest first. firstGap says that the first one is not the page's beginning: the
// lines it holds may be older.
func blameSteps(steps []authorStep, firstGap bool) []tagged {
	var cur []tagged
	pending := false // a revision with no text (redacted) or a hole in the numbers since the last one replayed
	for i, st := range steps {
		fresh := origin{by: st.By, day: stampDay(st.At), rev: st.Rev, path: st.Path}
		if st.Op != OpDelete && st.Body == "" {
			// a revision whose text is gone: nothing can be said of what it held
			pending = true
			continue
		}
		gap := pending || st.gap || (i == 0 && firstGap)
		pending = false
		if st.Op == OpDelete {
			cur = nil
			continue
		}
		cur = advance(cur, st.Body, fresh, gap)
	}
	return cur
}

func stampDay(at string) string {
	if len(at) >= 10 {
		return at[:10]
	}
	return at
}
