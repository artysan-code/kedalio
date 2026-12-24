// Package words tells when two words are forms of one: «noce» and «noci», «allergia» and «allergica», «plan» and
// «planned». It is what lets a search with no model find a fact asked in other forms than it was written in.
//
// It holds no dictionary. A language is a list of families, the endings one root takes in turn: two words are forms of one
// when they share a root long enough and what follows it is, in both, in one family. An ending says little on a short
// root («car», «care»), so each family says how long its root must be, and a few pairs that no rule tells apart are
// named one by one. Words are compared folded: lowercase, no accents, as the search index keeps them.
package words

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// A Family is the endings that one root takes in turn.
type Family struct {
	// Root is the fewest letters the root has, Loose the fewest when one of the two endings is weak (0: Root).
	Root, Loose int
	// After are the letters the root may end with; any when empty.
	After string
	// Doubled is the fewest letters of a root that doubles its last consonant before an ending (plan, planned); 0: none does.
	Doubled int
	// Ends are the endings, separated by spaces; «-» is none. Two of them join two words.
	Ends string
	// Weak are endings too common to join two words by themselves («o» and «a» of a verb): one of the two must be in Ends.
	Weak string
}

// Language is what the package knows of a language.
type Language struct {
	// Common are the words that say nothing of a question's subject: articles, prepositions, pronouns, the verbs «be» and
	// «have». Folded, as every word here.
	Common   string
	Families []Family
	// Roots are short roots that take endings which on another root of that length make another word more often than not
	// («nuovo» and «nuova», but «porto» and «porta»; «Kind» and «Kinder», but «Kamm» and «Kammer»), with those endings.
	Roots []Roots
	// Prefix is what a participle puts before the root (German «ge»).
	Prefix string
	// Same are words that are forms of one by no rule, one group a line («andare vado»); Apart pairs that a rule would join
	// and that are two words («universe university»), as roots: every form of the one is apart from every form of the other.
	Same, Apart string
}

// Roots are roots and the endings they take.
type Roots struct{ Roots, Ends string }

type family struct {
	root, loose, doubled int
	after                string
	ends, weak           map[string]bool
}

// table is every language's families, by ending: a memory mixes languages, and the families are strict enough to be tried
// together (words_test.go holds the pairs of all of them against the union).
var table = sync.OnceValue(func() (t struct {
	byEnd map[string][]*family
	// the groups a word is in: two languages may have the same word («posso»)
	same     map[string][]string
	groups   map[string][]string
	apart    []apart
	prefixes []string
	long     int
}) {
	t.byEnd, t.same, t.groups = map[string][]*family{}, map[string][]string{}, map[string][]string{}
	group := func(name, w string) {
		if !slices.Contains(t.same[w], name) {
			t.same[w] = append(t.same[w], name)
			t.groups[name] = append(t.groups[name], w)
		}
	}
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, e := range strings.Fields(s) {
			if e == "-" {
				e = ""
			}
			m[e] = true
			t.long = max(t.long, len(e))
		}
		return m
	}
	add := func(f *family) {
		for e := range f.ends {
			t.byEnd[e] = append(t.byEnd[e], f)
		}
		for e := range f.weak {
			if !f.ends[e] {
				t.byEnd[e] = append(t.byEnd[e], f)
			}
		}
	}
	// in the codes' order, so that the lists are the same from one start to the next
	for _, code := range slices.Sorted(maps.Keys(Languages)) {
		l := Languages[code]
		for _, f := range l.Families {
			loose := f.Loose
			if loose == 0 {
				loose = f.Root
			}
			add(&family{root: f.Root, loose: loose, doubled: f.Doubled, after: f.After, ends: set(f.Ends), weak: set(f.Weak)})
		}
		for _, g := range l.Roots {
			for _, r := range strings.Fields(g.Roots) {
				for _, e := range strings.Fields(g.Ends) {
					group(code+" "+r, r+strings.TrimPrefix(e, "-"))
				}
			}
		}
		if l.Prefix != "" {
			t.prefixes = append(t.prefixes, l.Prefix)
		}
		for _, line := range strings.Split(l.Same, "\n") {
			forms := strings.Fields(line)
			for _, w := range forms {
				group(code+" "+forms[0], w)
			}
		}
		from := map[string]map[string]bool{}
		for _, line := range strings.Split(l.Apart, "\n") {
			if p := strings.Fields(line); len(p) == 2 {
				for i, r := range p {
					if from[r] == nil {
						from[r] = map[string]bool{}
					}
					from[r][p[1-i]] = true
				}
			}
		}
		t.apart = append(t.apart, apart{from})
	}
	return t
})

// Related reports whether a and b, folded, are forms of one word. A word is related to itself.
func Related(a, b string) bool {
	if a == b {
		return true
	}
	t := table()
	// most words begin otherwise: only the listed ones and the participles have forms that do
	if !sameStart(a, b) {
		if !shareGroup(t.same, a, b) {
			for _, p := range t.prefixes {
				if strings.HasPrefix(a, p) || strings.HasPrefix(b, p) {
					return prefixed(t.byEnd, t.long, t.prefixes, a, b)
				}
			}
			return false
		}
		return true
	}
	if !shareGroup(t.same, a, b) && !joins(t.byEnd, t.long, a, b) && !prefixed(t.byEnd, t.long, t.prefixes, a, b) {
		return false
	}
	return !slices.ContainsFunc(t.apart, func(l apart) bool { return l.from[l.rootOf(a)][l.rootOf(b)] })
}

// apart is a language's Apart: the roots set apart from each root.
type apart struct{ from map[string]map[string]bool }

// rootOf is the root of the list a word is a form of: of those it begins with the longest («notes» is of «note», not of «not»).
func (l apart) rootOf(w string) string {
	for n := len(w); n > 0; n-- {
		if l.from[w[:n]] != nil {
			return w[:n]
		}
	}
	return ""
}

func sameStart(a, b string) bool { return len(a) > 1 && len(b) > 1 && a[0] == b[0] && a[1] == b[1] }

func shareGroup(same map[string][]string, a, b string) bool {
	return slices.ContainsFunc(same[a], func(g string) bool { return slices.Contains(same[b], g) })
}

// prefixed joins gespeichert and speichern: a participle's prefix is before the root, and its ending a short one.
func prefixed(byEnd map[string][]*family, long int, prefixes []string, a, b string) bool {
	for _, p := range prefixes {
		if x, ok := strings.CutPrefix(a, p); ok && participle(x) && joins(byEnd, long, x, b) {
			return true
		}
		if y, ok := strings.CutPrefix(b, p); ok && participle(y) && joins(byEnd, long, a, y) {
			return true
		}
	}
	return false
}

func participle(w string) bool {
	return len(w) >= 5 && (strings.HasSuffix(w, "t") || strings.HasSuffix(w, "en"))
}

// joins looks for a root both words share, the longest first.
func joins(byEnd map[string][]*family, long int, a, b string) bool {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	for k := n; k >= 2; k-- {
		x, y := a[k:], b[k:]
		if len(x) > long || len(y) > long {
			return false
		}
		if joined(byEnd, a[:k], x, y, false) {
			return true
		}
		// plan, planned: what follows the root opens with its last letter again
		if last := a[k-1]; !strings.ContainsRune("aeiouy", rune(last)) {
			if len(y) > 0 && y[0] == last && joined(byEnd, a[:k], x, y[1:], true) || len(x) > 0 && x[0] == last && joined(byEnd, a[:k], y, x[1:], true) {
				return true
			}
		}
	}
	return false
}

// joined is whether one family holds both endings of a root.
func joined(byEnd map[string][]*family, root, x, y string, doubled bool) bool {
	letters := utf8.RuneCountInString(root)
	for _, f := range byEnd[x] {
		if f.after != "" && !strings.ContainsRune(f.after, rune(root[len(root)-1])) {
			continue
		}
		least := f.loose
		switch {
		case f.ends[x] && f.ends[y]:
			least = f.root
		case f.weak[x] && f.weak[y] || !f.ends[y] && !f.weak[y]:
			continue
		}
		if doubled {
			if f.doubled == 0 {
				continue
			}
			least = f.doubled
		}
		if letters >= least {
			return true
		}
	}
	return false
}

// Starts are the beginnings the forms of a word may have, folded: where to look for them in a sorted list of words. The forms
// that share no beginning with it are Listed.
func Starts(w string) []string {
	head := func(s string) string {
		n := 0
		for i := range s {
			if n == rootLetters {
				return s[:i]
			}
			n++
		}
		return s
	}
	out := []string{head(w)}
	for _, p := range table().prefixes {
		if x, ok := strings.CutPrefix(w, p); ok && participle(x) {
			out = append(out, head(x))
		}
		out = append(out, p+head(w))
	}
	return out
}

// rootLetters is the length of the beginning Starts gives: the shortest root of most families. A root of two letters («fry»,
// «fried») is found by its word all the same when the list has it.
const rootLetters = 2

// Listed are the forms of a word that no rule makes («go», «went»), the word itself left out.
func Listed(w string) []string {
	t := table()
	var out []string
	for _, g := range t.same[w] {
		for _, x := range t.groups[g] {
			if x != w && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	return out
}

// Fold is a word as Related compares it: lowercase, no accents, «ß» as «ss».
func Fold(w string) string {
	w = strings.ReplaceAll(strings.ToLower(w), "ß", "ss")
	for i := 0; i < len(w); i++ {
		if w[i] >= utf8.RuneSelf {
			out, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), w)
			if err != nil {
				return w
			}
			return out
		}
	}
	return w
}

// common are the Common words of each language.
var common = sync.OnceValue(func() map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for code, l := range Languages {
		out[code] = map[string]bool{}
		for _, w := range strings.Fields(l.Common) {
			out[code][w] = true
		}
	}
	return out
})

// Common reports whether a word, folded, says nothing of a question's subject in the language of this code. A word is
// asked about in the memory's own language: German «war» and «die» are words of substance in English.
func Common(code, w string) bool { return common()[code][w] }
