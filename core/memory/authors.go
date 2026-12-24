package memory

import (
	"regexp"
	"strings"

	"kedalio/core/frontmatter"
)

// AuthorsMaxRevisions is how many of a page's last revisions LineAuthors compares; an older page says so.
const AuthorsMaxRevisions = 200

// lcsCells is the most cells of the table the line diff fills for one pair of revisions; a bigger change falls back
// to matching equal lines in order, which still keeps a moved line's author.
const lcsCells = 4_000_000

// HiddenMark starts the placeholder a redacted value is replaced by (vault.Hidden): a line that holds it had another
// form once, so a line that shows up in its place is not known to be new.
const HiddenMark = "‹hidden"

// LineAuthor is one non-empty line of a page with the revision that introduced it in its present form.
type LineAuthor struct {
	Text string
	By   string
	Day  string // YYYY-MM-DD, UTC
	At   string // the revision's stamp
	Rev  int
	// Path is the page the revision belongs to when the page was moved and this line comes from before the move.
	Path string
	// Unknown: the line is older than what could be read; At and Day are the first revision that shows it, so
	// "unknown before". By and Rev are empty.
	Unknown bool
}

// LineAuthorsResult is LineAuthors' answer.
type LineAuthorsResult struct {
	Lines []LineAuthor
	// Compared is the number of revisions read; More is true when the page has older ones that were not.
	Compared int
	More     bool
	// MovedFrom is the first old path whose history was followed through a recorded move.
	MovedFrom string
	// UnrecordedMove is true when a revision that began the page looks like a move nobody recorded (another page with
	// the same text was removed at that moment): the lines that came with it are unknown.
	UnrecordedMove bool
}

type origin struct {
	by, at, path string
	rev          int
	unknown      bool
}

type tagged struct {
	key, text string
	from      origin
}

// authorStep is one revision to replay (without its body, which is read when its turn comes); gap says that
// something between it and the one before is missing or unknowable.
type authorStep struct {
	Revision
	gap bool
}

var (
	listMarkRe = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	spacesRe   = regexp.MustCompile(`\s+`)
	linkToRe   = regexp.MustCompile(`\[\[[^\]|#]*`)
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
// origin, a new one gets the revision's, or "unknown before" when the revision cannot say (a gap before it, or a line
// that was redacted and may be this one in another form). A line whose links alone point elsewhere, as after a page they
// name was moved, is not new either, unless an outsider changed them: the words are still those of who wrote it.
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
	pool, relinked := map[string][]int{}, map[string]origin{}
	redacted := 0
	for i, p := range prev {
		if !used[i] {
			pool[p.key] = append(pool[p.key], i)
			if strings.Contains(p.key, "[[") {
				relinked[linkToRe.ReplaceAllString(p.key, "[[")] = p.from
			}
			if strings.Contains(p.text, HiddenMark) {
				redacted++
			}
		}
	}
	unknown := origin{at: fresh.at, path: fresh.path, unknown: true}
	for j := range next {
		was, sameWords := relinked[linkToRe.ReplaceAllString(next[j].key, "[[")]
		switch {
		case m[j] >= 0:
			next[j].from = prev[m[j]].from
		case len(pool[next[j].key]) > 0:
			q := pool[next[j].key]
			next[j].from = prev[q[0]].from
			if strings.Contains(prev[q[0]].text, HiddenMark) {
				redacted--
			}
			pool[next[j].key] = q[1:]
		case sameWords && !strings.HasSuffix(fresh.by, "]"):
			next[j].from = was
		case gap:
			next[j].from = unknown
		case redacted > 0:
			redacted--
			next[j].from = unknown
		default:
			next[j].from = fresh
		}
	}
	return next
}

func stampDay(at string) string {
	if len(at) >= 10 {
		return at[:10]
	}
	return at
}
