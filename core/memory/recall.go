package memory

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"kedalio/core/frontmatter"
	"kedalio/core/memory/search"
	"kedalio/core/memory/words"
)

// Recall is everything the memory holds about a subject, in one call and within a budget. The hybrid search's pages are the seeds; a personalized PageRank spreads from
// them along links and relations, so a page that never says the query's words but sits next to what does (the people
// of a game, another project on the same API) comes up too. The answer is a pack: the strongest pages in full, the
// others by title and lede with the edge that brought them. An empty query is the core: who the owner is, what moved
// lately.
//
// The memory imports search for its types and its index; search does not import the memory (only its external
// tests do), so the packages stay acyclic.

// RecallWeights are the constants that tune recall, in one place.
type RecallWeights struct {
	// Damping is how far the activation walks before it jumps back to the seeds (HippoRAG's 0.5 keeps it near them).
	Damping float64
	// WRel, WLink and WMeaning weigh an edge: a named relation, a link dropped in a sentence, a nearness of meaning
	// (scaled by how near).
	WRel, WLink, WMeaning float64
	// Episode: what happened (the diary) bridges subjects but answers few questions by itself.
	Episode float64
	// SeedMin: a hit under this share of the best one is noise, not a seed.
	SeedMin float64
	// Strong: a seed under this share of the best one is weak; it stays only when a written link joins it to a strong
	// one.
	Strong float64
	// FullShare is the share of the budget the pages in full may take.
	FullShare float64
	// EpisodesMax is the diary days among the related pages.
	EpisodesMax int
	// RecentSeed and RecentEpisodes: a question that speaks of time («ieri», «questa settimana»): the window's
	// episodes about the subject join the seeds at this share of the best, and this many of them may sit among the
	// related pages.
	// no answer moved on the three eval sets (2026-12-04); kept for the questions of time, which the sets ask few of.
	RecentSeed     float64
	RecentEpisodes int
	// OutsideWindow: an episode outside that window counts for this share of its activation.
	// no answer moved on the three eval sets (2026-12-04); kept for the questions of time.
	OutsideWindow float64
	// FloorMeaning and FloorRare are the floor under which the memory has nothing about the question: the cosine of the
	// nearest page found, and FloorRare times the share of the question's words a page holds (each weighed by how rare it
	// is in the memory), must together come within FloorMeaning of the account's «near» threshold.
	// Set 2026-12-24 on LongMemEval: 470 questions asked of their own chats, 500 of another question's. The floor before it
	// (60% of the words, or one of them in a title) hid 46 of the 470; this one 4, and it is as silent on the real memory's
	// questions about things it does not hold.
	FloorMeaning, FloorRare float64
	// FloorShare is the floor with no model: the share of the rare words alone, for a question of more than shortQuestion
	// words, which a page answers in other words. FloorWords is the one of a shorter question: the plain share of its words
	// some seed must hold, unless its title holds one. 0: never nothing. With words alone the old floor hid 219 of the 470.
	FloorShare, FloorWords float64
	// ChildPrefer: 1: a hub's child that holds a query word the hub lacks leads it and the hub's other children are
	// left out; 0: off.
	// no answer moved on the three eval sets (2026-12-04); kept for questions that single out a hub's child.
	ChildPrefer float64
	// ChildSpread: a seed under this share of the best one does not hand its activation to its children.
	// no answer moved on the three eval sets (2026-12-04); kept for questions that single out a hub's child.
	ChildSpread float64
	// CoverageWeight: a search hit counts for this share of its score by how many of the query's words its page
	// holds (0: by its rank alone).
	CoverageWeight float64
	// HubFocus: 1: when a page linked to a seed hub holds more of the question's words than the hub, the hub's plain
	// links to pages that hold fewer stay out; 0: off.
	HubFocus float64
	// FolderAka: a hub's aka that the question holds counts as held by the pages of the hub's folder, which lifts the
	// ones that hold the question's other words; the share of the hub's weight such a page starts from (0: off).
	FolderAka float64
	// TitleBonus is the share a page's score grows by when its title holds all the query's words (less by its share of
	// them): enough to settle a close call, not to put a page that holds few of the words over one that holds them all.
	// 0.3 until 2026-12-16; 0.8 moved three real answers up and none down on the three eval sets (plateau 0.6 to 1.0,
	// 1.2 moves one down).
	TitleBonus float64
	// SeedBoost: a page the search itself found counts this much more, by its seed weight, in the final order. The
	// activation alone lets a hub that many seeds link to pass the page the search ranked first (0: off). Moved four
	// answers up and none down at 0.3 (0.45 and over move one down).
	SeedBoost float64
	// SkillBoost: a page of the skills area (know-how that belongs to no project) the search found counts this much
	// more, by its seed weight. Nothing links to it, while the pages of the project it was learned in link to one
	// another and pass each other their activation, so a general question put it behind them (0: off).
	SkillBoost float64
	// ArchiveShare: a page kept in an archive folder counts for this share of its score in the final order when a live page
	// on its subject says as much of the question (outOfDate): it says the same words, about how things were. A project's
	// history gets no such share: «why did we decide» is answered there, and at 0.7 a right answer lost the first place.
	ArchiveShare float64
	// SameSubject is the nearness (cosine) from which a live page is taken to be about what an archived one is about.
	SameSubject float64
	// ProjectBoost: a live page of a project the question names counts this much more, and the skills area loses its
	// SkillBoost: the question is about that project, not about the know-how.
	ProjectBoost float64
	// PassageMax: this many pages past the ones in full come with their words, while the budget lasts: a short page whole
	// (WholeChars, NearChars), a longer one by the passage the search found in it, at most PassageChars characters. The
	// others are a line with their title (0: all of them, as until 2026-12-24, with FullMax 4). On the real memory's natural
	// questions the right page came back and its words did not one time in four; one page in full and three of these take
	// no more room than the two to three pages in full there were. With PageChars 1500 and NearChars 1800 more short pages
	// come whole, and a judge that did not know which was which liked that better on real queries (29 to 14 against the old
	// pack, this one 29 to 22): it is the pack to have when an answer may be a tenth longer, a fifth at worst (size_test.go in core/mcp).
	PassageMax, PassageChars int
	// NearSearch is how much the search's own order counts, beside recall's, in choosing those pages: recall's follows the
	// links and drops a page only the meaning found when no link joins it to a stronger one, which is where a question said
	// in other words than the page's has its answer.
	NearSearch float64
	// PageChars is how much of a page comes in full, in characters as sent: a longer page is an excerpt, its opening and
	// the passage the search found past it.
	PageChars int
	// WholeChars: a page past the ones in full that is no longer than this comes whole, not as a passage, while those pages
	// together stay within NearChars, a passage for each one still to come counted.
	WholeChars, NearChars      int
	Seeds, FullMax, RelatedMax int
}

// DefaultRecallWeights are today's weights.
var DefaultRecallWeights = RecallWeights{
	// 0.4, not HippoRAG's 0.5 (2026-12-04): on the fictional set and on two private sets of the owner's real memory
	// (with meaning) it moved 4 answers up in each and none down; 0.25 and 0.3 moved one down.
	Damping:        0.4,
	WRel:           1,
	WLink:          0.5,
	WMeaning:       0.5,
	Episode:        0.5,
	SeedMin:        0.4,
	Strong:         0.8,
	FullShare:      0.6,
	EpisodesMax:    2,
	RecentSeed:     0.8,
	RecentEpisodes: 8,
	OutsideWindow:  0.2,
	FloorMeaning:   0.10,
	FloorRare:      0.4,
	FloorShare:     0.25,
	FloorWords:     0.6,
	ChildPrefer:    1,
	ChildSpread:    0.8,
	CoverageWeight: 0.5,
	HubFocus:       1,
	FolderAka:      0.9,
	TitleBonus:     0.8,
	SeedBoost:      0.3,
	SkillBoost:     0.5,
	ArchiveShare:   0.4,
	SameSubject:    0.85,
	ProjectBoost:   0.5,
	PageChars:      1500,
	PassageMax:     3,
	PassageChars:   420,
	WholeChars:     1000,
	NearChars:      1800,
	NearSearch:     0.5,
	Seeds:          15,
	FullMax:        1,
	RelatedMax:     6,
}

const (
	iterations = 20
	// shortQuestion is the most content words of a question that names what it wants in few words. Two: with three, «chi è
	// allergico alla frutta secca» was refused a page that says who is allergic (14 of 180 questions in six languages).
	shortQuestion = 2
	// rareName: a page is named by a word of the question when the word is this rare beside the question's rarest one.
	rareName = 0.6
	// docFloorWords is the share of a multi-word query's words a document's passage must hold to be shown.
	docFloorWords = 0.75
	// meaningTimeout is how long recall waits for the model before it goes on with the words: longer than a search's,
	// because a recall that loses the meaning lane may then say "nothing relevant" about what the memory holds.
	meaningTimeout = 10 * time.Second
	// namedInside is the weight of a page named by a run of words inside a longer question, over the best hit's 1: it
	// leads the pack, yet a specific child of it the question also asks for (found by its own words) comes next to it.
	namedInside = 1.5
	// taskClosed: a task that is done or dropped is history; it says little about the subject beside the open work.
	taskClosed = 0.2
	// supersededShare: a page its front matter marks superseded or obsolete counts for this share of its score, so the
	// page that replaced it comes first while it stays findable as history. Read from the page, not the index: no
	// chunk carries the flag.
	supersededShare = 0.3
	// usualBudget is the tokens of a recall whose caller asks for no other number.
	usualBudget = 2000
	// pageChars is how much of a page comes in full, in characters as sent: a longer page is an excerpt, and the budget
	// counts the excerpt, not the page. The page that leads may have more (roomLeft).
	pageChars = 1500
	// PageCharsMost is the most of a page a recall hands over, which the connector sends as it is.
	PageCharsMost = 3300
	// nearRank is the constant of the reciprocal rank that joins the two orders of the pages past the ones in full.
	nearRank = 5
	// coreFull is the pages in full of the core (an empty query): nothing was searched, so no passage stands for a page.
	coreFull = 4
	// pageOverhead is what a page of the pack costs besides its body (its path, its title, the marks around them), and
	// linesRoom what the passages leave to the related lines, a path and a title each.
	pageOverhead = 40
	linesRoom    = 150
	// headingChars is the most of a heading shown over a passage.
	headingChars = 120
	// gap stands for the text an excerpt leaves out.
	gap = "[…]"
	// childrenMax is the children of a hub looked at for the question's words, childShare the share of the hub's
	// weight a child it brings in starts from.
	childrenMax = 40
	childShare  = 0.9
	// subjectsMax is the pages named by a question of time, besides the seeds, whose episodes are looked for.
	subjectsMax = 8
	// recordShare: an episode that is only a record counts for this share of its activation, so the page it is about
	// comes first.
	recordShare = 0.4
)

// stopwords say nothing about the subject of a question, Italian and English.
var stopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words.Languages["it"].Common + " " + words.Languages["en"].Common) {
		m[w] = true
	}
	return m
}()

// utf16Len is a string's length in UTF-16 units, which the tokens are counted and cut in (the clients measure them so).
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// prefixUnits is the first n UTF-16 units of s (a pair cut in half is dropped).
func prefixUnits(s string, n int) string {
	if n <= 0 {
		return ""
	}
	u := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if u+w > n {
			return s[:i]
		}
		u += w
	}
	return s
}

// Tokens is a rough count of tokens: four characters each, which is what the models' tokenizers average on prose.
func Tokens(s string) int { return (utf16Len(s) + 3) / 4 }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// wordMatcher finds a set of literal phrases that stand alone: not inside a longer word. Go's regexp has no
// look-around, so the boundaries are checked here.
type wordMatcher struct{ re *regexp.Regexp }

func newWordMatcher(alts string) wordMatcher {
	return wordMatcher{regexp.MustCompile("(?i)^(?:" + alts + ")")}
}

// find returns the byte ranges of the matches, left to right, none overlapping.
func (m wordMatcher) find(s string) [][2]int {
	var out [][2]int
	prev := rune(-1)
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if prev == -1 || !isWordRune(prev) {
			if loc := m.re.FindStringIndex(s[i:]); loc != nil && loc[1] > 0 {
				end := i + loc[1]
				if next, _ := utf8.DecodeRuneInString(s[end:]); end == len(s) || !isWordRune(next) {
					out = append(out, [2]int{i, end})
					prev, _ = utf8.DecodeLastRuneInString(s[:end])
					i = end
					continue
				}
			}
		}
		prev = r
		i += w
	}
	return out
}

func (m wordMatcher) replace(s, with string) string {
	var b strings.Builder
	at := 0
	for _, loc := range m.find(s) {
		b.WriteString(s[at:loc[0]])
		b.WriteString(with)
		at = loc[1]
	}
	b.WriteString(s[at:])
	return b.String()
}

// when is an expression of time, each with the days back from today it covers: [first, last]. Italian and English.
var when = []struct {
	m    wordMatcher
	back [2]int
}{
	{newWordMatcher("oggi|today"), [2]int{0, 0}},
	{newWordMatcher("ieri|yesterday"), [2]int{1, 1}},
	{newWordMatcher("la settimana scorsa|scorsa settimana|last week|previous week"), [2]int{13, 7}},
	{newWordMatcher("questa settimana|quest'ultima settimana|ultima settimana|ultimi giorni|ultimi tempi|ultimamente|di recente|" +
		"recentemente|this week|past week|last few days|past few days|last days|recent days|lately|recently"), [2]int{6, 0}},
	{newWordMatcher("questo mese|this month"), [2]int{29, 0}},
}

const dayLayout = "2006-01-02"

// dayOf is the calendar day of t in its own zone.
func dayOf(t time.Time) string { return t.Format(dayLayout) }

type timeWin struct{ From, To, Rest string }

var spaces = regexp.MustCompile(`\s+`)

// timeWindow is the days a question speaks of («ieri», «questa settimana», «lately»), as From and To (YYYY-MM-DD,
// both included), and the question without those words; nil when it names no time.
func timeWindow(q string, now time.Time) *timeWin {
	reach, end, rest := -1, math.MaxInt, q
	for _, w := range when {
		if len(w.m.find(q)) == 0 {
			continue
		}
		reach = max(reach, w.back[0])
		end = min(end, w.back[1])
		rest = w.m.replace(rest, " ")
	}
	if reach < 0 {
		return nil
	}
	y, m, d := now.Date()
	at := func(back int) string { return time.Date(y, m, d-back, 0, 0, 0, 0, now.Location()).Format(dayLayout) }
	// the widest reach back and the nearest end: «ieri e questa settimana» is the week
	return &timeWin{From: at(reach), To: at(end), Rest: strings.TrimSpace(spaces.ReplaceAllString(rest, " "))}
}

var past = newWordMatcher("prima|una volta|un tempo|quando|storia|storico|cronologia|passato|history|historical|before|used to|" +
	"formerly|previously|back then|when|(?:a|ad|in|di|da|nel|ai|of|during|since|from)\\s+(?:gennaio|febbraio|marzo|aprile|" +
	"maggio|giugno|luglio|agosto|settembre|ottobre|novembre|dicembre|january|february|march|april|may|june|july|" +
	"august|september|october|november|december)")

// aboutPast: the question looks back — a time window («ieri») or a cue of the past («prima», «una volta»,
// «a settembre», «quando», «storia», «used to», «in March»): then a page's history is part of the answer.
func aboutPast(q string, now time.Time) bool {
	return timeWindow(q, now) != nil || len(past.find(q)) > 0
}

// withoutHistory is the body without its `## Storia` / `## History` / `## Earlier` section (up to the next `## ` heading), and
// whether it had one.
func withoutHistory(body string) (string, bool) {
	var out []string
	skipping, had := false, false
	for _, l := range strings.Split(body, "\n") {
		if h2.MatchString(l) {
			skipping = historyHead.MatchString(l)
		}
		if skipping {
			had = true
		} else {
			out = append(out, l)
		}
	}
	if !had {
		return body, false
	}
	return strings.TrimRightFunc(strings.Join(out, "\n"), unicode.IsSpace) + "\n", true
}

type edge struct {
	to int
	w  float64
	// rel is the relation's name, "" for a plain link; meaning marks a nearness of meaning, not a link.
	rel     string
	meaning bool
}

// graph is the pages and their edges, both ways. adj is per node index: its neighbours.
type graph struct {
	nodes []string
	adj   [][]edge
	index map[string]int
}

// seedSet is the seeds (node index → weight) in the order they were added, which the walk over them depends on.
type seedSet struct {
	keys []int
	w    map[int]float64
}

func newSeeds() *seedSet { return &seedSet{w: map[int]float64{}} }

func (s *seedSet) set(i int, w float64) {
	if _, ok := s.w[i]; !ok {
		s.keys = append(s.keys, i)
	}
	s.w[i] = w
}

func (s *seedSet) has(i int) bool { _, ok := s.w[i]; return ok }

func (s *seedSet) del(i int) {
	if _, ok := s.w[i]; !ok {
		return
	}
	delete(s.w, i)
	for k, x := range s.keys {
		if x == i {
			s.keys = append(s.keys[:k:k], s.keys[k+1:]...)
			break
		}
	}
}

func (s *seedSet) size() int { return len(s.keys) }

// filter is a new set of the seeds keep accepts.
func (s *seedSet) filter(keep func(i int, w float64) bool) *seedSet {
	out := newSeeds()
	for _, i := range s.keys {
		if keep(i, s.w[i]) {
			out.set(i, s.w[i])
		}
	}
	return out
}

// activate is the personalized PageRank of seeds over an undirected weighted graph.
func activate(g *graph, seeds *seedSet, d float64, n int) []float64 {
	size := len(g.nodes)
	total := 0.0
	for _, i := range seeds.keys {
		total += seeds.w[i]
	}
	if total == 0 {
		total = 1
	}
	p := make([]float64, size)
	for _, i := range seeds.keys {
		p[i] = seeds.w[i] / total
	}
	deg := make([]float64, size)
	for u, es := range g.adj {
		for _, e := range es {
			deg[u] += e.w
		}
	}
	r := append([]float64(nil), p...)
	for k := 0; k < n; k++ {
		next := make([]float64, size)
		for u := 0; u < size; u++ {
			if r[u] == 0 {
				continue
			}
			// a node with no edges gives its share back to the seeds, so nothing leaks out of the walk
			if deg[u] == 0 {
				for v := 0; v < size; v++ {
					next[v] += d * r[u] * p[v]
				}
				continue
			}
			for _, e := range g.adj[u] {
				next[e.to] += d * r[u] * e.w / deg[u]
			}
		}
		for v := 0; v < size; v++ {
			next[v] += (1 - d) * p[v]
		}
		r = next
	}
	return r
}

// nextTo is `from` and the nodes a written link (not a nearness of meaning) joins to them.
func nextTo(g *graph, from []int) map[int]bool {
	out := map[int]bool{}
	var list []int
	for _, i := range from {
		if !out[i] {
			out[i] = true
			list = append(list, i)
		}
	}
	for _, u := range list {
		for _, e := range g.adj[u] {
			if !e.meaning {
				out[e.to] = true
			}
		}
	}
	return out
}

// noSeed stands for «no page» where a seed index is optional.
const noSeed = -1

// dropStranded is seeds without the weak ones (under strong) that no written link joins to a strong one; keep names
// the seed that stays whatever it weighs. A seed's weight is the search's score, which in a long question can favour a
// page that holds two of its words: one that holds more of the query's words (cover) than any strong seed is not weak
// evidence, and stays.
func dropStranded(g *graph, seeds *seedSet, keep int, strong float64, cover map[int]int) *seedSet {
	var from []int
	bar := 0
	for _, i := range seeds.keys {
		if seeds.w[i] >= strong {
			from = append(from, i)
			bar = max(bar, cover[i])
		}
	}
	reached := nextTo(g, from)
	return seeds.filter(func(i int, w float64) bool {
		return w >= strong || i == keep || reached[i] || cover[i] > bar
	})
}

// dropPartial: when some seed holds every term of the query, a seed that holds only some of them goes unless the
// meaning also found it or a written link joins it to a seed that holds them all («Meta e WhatsApp» is not a page
// that says «WhatsApp» once in a list). cover is the terms each seed holds, total the terms of the query.
func dropPartial(g *graph, seeds *seedSet, cover map[int]int, total int, byMeaning map[int]bool, keep int) *seedSet {
	var full []int
	for _, i := range seeds.keys {
		if cover[i] >= total {
			full = append(full, i)
		}
	}
	if len(full) == 0 {
		return seeds
	}
	reached := nextTo(g, full)
	return seeds.filter(func(i int, _ float64) bool {
		return cover[i] >= total || byMeaning[i] || i == keep || reached[i]
	})
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

func wordsOf(s string) []string { return wordRe.FindAllString(strings.ToLower(s), -1) }

// contentTerms are the content words of a query: no stopwords, none under two letters.
func contentTerms(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range wordsOf(q) {
		if len(out) == questionTerms {
			break
		}
		if utf16Len(w) > 1 && !stopwords[w] && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// content is the terms without the common words of the memory's own language; contentTerms knows the Italian and English ones.
func (s *Store) content(terms []string) []string {
	code := LanguageOf(s.Areas).Code
	if code == "it" || code == "en" {
		return terms // contentTerms took theirs out as they are written: without its accent «tè» would be one of them
	}
	return slices.DeleteFunc(terms, func(t string) bool { return words.Common(code, words.Fold(t)) })
}

// QuestionTerms are a question's content words with accents folded, to match text that is no page (what waits in the
// inbox).
func QuestionTerms(q string) []string {
	var out []string
	for _, t := range contentTerms(q) {
		if f := Fold(t); !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// Holds is how many of QuestionTerms' terms the text holds, in any form of theirs (package words): the text is no page, so no
// index says which forms the memory knows.
func Holds(text string, terms []string) int {
	n, said := 0, wordsOf(Fold(text))
	exact := coveredTerms(Fold(text), terms)
	for _, t := range terms {
		if exact[t] || slices.ContainsFunc(said, func(w string) bool { return words.Related(words.Fold(t), words.Fold(w)) }) {
			n++
		}
	}
	return n
}

// coveredTerms are the terms the text holds; a long term also matches the words that start with it less its last
// letter (gioca, giocare).
func coveredTerms(text string, terms []string) map[string]bool {
	return coveredForms(text, terms, nil)
}

// coveredForms is coveredTerms with, for some terms, the other forms of them to count as said (search.Index.Forms).
func coveredForms(text string, terms []string, forms map[string][]string) map[string]bool {
	said := wordsOf(text)
	out := map[string]bool{}
	for _, t := range terms {
		stem := ""
		if utf16Len(t) >= 5 {
			_, w := utf8.DecodeLastRuneInString(t)
			stem = t[:len(t)-w]
		}
		for _, w := range said {
			if w == t || (stem != "" && strings.HasPrefix(w, stem)) || len(forms[t]) > 0 && slices.Contains(forms[t], Fold(w)) {
				out[t] = true
				break
			}
		}
	}
	return out
}

func coverage(text string, terms []string) int { return len(coveredTerms(text, terms)) }

// preferChildren is the order with the children that hold a query word their hub lacks lifted to just before it. lift
// maps a hub to those children.
func preferChildren(order []int, lift map[int][]int) []int {
	out := append([]int(nil), order...)
	indexOf := func(x int) int {
		for k, y := range out {
			if y == x {
				return k
			}
		}
		return -1
	}
	for _, hub := range order {
		kids, ok := lift[hub]
		if !ok {
			continue
		}
		at := indexOf(hub)
		var moved []int
		for k, i := range out {
			if k > at && slices.Contains(kids, i) {
				moved = append(moved, i)
			}
		}
		if len(moved) == 0 {
			continue
		}
		for _, k := range moved {
			j := indexOf(k)
			out = append(out[:j], out[j+1:]...)
		}
		h := indexOf(hub)
		out = append(out[:h], append(append([]int(nil), moved...), out[h:]...)...)
	}
	return out
}

// siblingCut is, for a hub, all its children and those that keep their edge.
type siblingCut struct {
	hub        int
	kids, keep []int
}

// withoutSiblings is the graph without the edges that go from a hub to those of its children it is not to spread to.
// The reverse edges stay.
func withoutSiblings(g *graph, cuts []siblingCut) *graph {
	if len(cuts) == 0 {
		return g
	}
	adj := append([][]edge(nil), g.adj...)
	for _, c := range cuts {
		var kept []edge
		for _, e := range adj[c.hub] {
			if !slices.Contains(c.kids, e.to) || slices.Contains(c.keep, e.to) {
				kept = append(kept, e)
			}
		}
		adj[c.hub] = kept
	}
	return &graph{nodes: g.nodes, adj: adj, index: g.index}
}

// recaller reads the memory for one recall: the pages it looks at twice are read once.
type recaller struct {
	s     *Store
	ctx   context.Context
	docs  map[string]*Doc
	known map[string]bool
}

func (s *Store) recaller(ctx context.Context) *recaller {
	return &recaller{s: s, ctx: ctx, docs: map[string]*Doc{}, known: map[string]bool{}}
}

func (r *recaller) get(path string) (*Doc, error) {
	if r.known[path] {
		return r.docs[path], nil
	}
	d, err := r.s.Get(r.ctx, path)
	if err != nil {
		return nil, err
	}
	r.known[path], r.docs[path] = true, d
	return d, nil
}

// pairs reads two-column rows of a query into memory, so no cursor stays open while the next query runs.
func (r *recaller) pairs(q string, args ...any) ([][2]string, error) {
	rows, err := r.s.db.QueryContext(r.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out = append(out, [2]string{a, b})
	}
	return out, rows.Err()
}

var (
	folderRe  = regexp.MustCompile(`^(.+)/[^/]+\.md$`)
	handoffRe = regexp.MustCompile(`(?i)handoff`)
)

var parentRe = regexp.MustCompile(`(?i)(?:pagina madre|pagina padre|madre|parent page|parent)[^\[\n]{0,12}\[\[([^\]|#]+)`)

// childrenOf is a hub's children (never tasks or episodes): the pages that say they are `part_of` it or name it as
// their parent page, those that link to it and are linked back by a hub that links out more, and the pages in the
// folder named like it (`infra/venus.md` holds `infra/venus/*.md`). Node indexes, in the order they were found.
func (r *recaller) childrenOf(g *graph, kindOf map[string]Kind) (map[int][]int, error) {
	out := map[int][]int{}
	seen := map[[2]int]bool{}
	add := func(hub, kid int) {
		if hub < 0 || kid < 0 || hub == kid || seen[[2]int{hub, kid}] {
			return
		}
		// a task or a diary day that is «part of» a project is its work or its history, not a page about a part of it
		if k := kindOf[g.nodes[kid]]; k == KindTask || k == KindEpisode {
			return
		}
		seen[[2]int{hub, kid}] = true
		out[hub] = append(out[hub], kid)
	}
	idx := func(p string) int {
		if i, ok := g.index[p]; ok {
			return i
		}
		return -1
	}
	resolve, err := r.s.Resolver(r.ctx)
	if err != nil {
		return nil, err
	}
	resolveIdx := func(target string) int {
		if p := resolve(target); p != "" {
			return idx(p)
		}
		return -1
	}
	parts, err := r.pairs("select src, dst from links where rel = 'part_of' order by src, dst")
	if err != nil {
		return nil, err
	}
	for _, l := range parts {
		add(resolveIdx(l[1]), idx(l[0]))
	}
	// a hub and a child that link to each other: the one that links out at least twice as much is the hub
	all, err := r.pairs("select src, dst from links order by src, dst")
	if err != nil {
		return nil, err
	}
	var sentOrder [][2]int
	sent := map[[2]int]bool{}
	outDeg := map[int]int{}
	for _, l := range all {
		from, dst := idx(l[0]), resolveIdx(l[1])
		if from < 0 || dst < 0 || from == dst {
			continue
		}
		if !sent[[2]int{from, dst}] {
			sent[[2]int{from, dst}] = true
			sentOrder = append(sentOrder, [2]int{from, dst})
		}
		outDeg[from]++
	}
	for _, k := range sentOrder {
		x, y := k[0], k[1]
		if x < y && sent[[2]int{y, x}] {
			dx, dy := outDeg[x], outDeg[y]
			if dx >= 2*dy {
				add(x, y)
			} else if dy >= 2*dx {
				add(y, x)
			}
		}
	}
	// …and a page that names another as its parent page («pagina madre → [[x]]»)
	pages, paths, err := r.s.sayings(r.ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		for _, parent := range pages[p].parents {
			add(resolveIdx(mdExt.ReplaceAllString(strings.TrimSpace(parent), "")), idx(p))
		}
	}
	for kid, path := range g.nodes {
		if m := folderRe.FindStringSubmatch(path); m != nil {
			add(idx(m[1]+".md"), kid)
		}
	}
	return out, nil
}

// episodeDay is an episode and the day it belongs to: a diary day by its name, any other episode by its last change.
type episodeDay struct{ path, day string }

var dayInPath = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

func (r *recaller) episodeDays() ([]episodeDay, error) {
	rows, err := r.pairs("select path, updated from docs where deleted = 0 and kind = 'episode' order by path")
	if err != nil {
		return nil, err
	}
	out := make([]episodeDay, len(rows))
	for i, row := range rows {
		day := dayInPath.FindString(row[0])
		if day == "" {
			day = row[1][:min(10, len(row[1]))]
		}
		out[i] = episodeDay{row[0], day}
	}
	return out, nil
}

// recordPages are the episodes that are only a record of a subject, not its story: a task's log, a handoff, a diary
// day already folded into its week page (front matter `summarised:`, the value being that page). The value is the page
// they stand for, "" when they have none.
func (r *recaller) recordPages() (map[string]string, error) {
	rows, err := r.pairs("select path, '' from docs where deleted = 0 and kind = 'episode' order by path")
	if err != nil {
		return nil, err
	}
	pages, _, err := r.s.sayings(r.ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range rows {
		if week := pages[row[0]].week; week != "" {
			out[row[0]] = mdExt.ReplaceAllString(week, "") + ".md"
		} else if handoffRe.MatchString(row[0]) || isLogPath(row[0]) {
			out[row[0]] = ""
		}
	}
	return out, nil
}

// episodesIn are the episodes (diary days, task logs) of a window of days that link to, or name, one of the subjects
// (or a task written into one of them): the diary days first, most recent first, max at most.
func (r *recaller) episodesIn(g *graph, subjects []int, from, to string, max int) ([]int, error) {
	isSubject := map[int]bool{}
	var titles []string
	for _, i := range subjects {
		isSubject[i] = true
		d, err := r.get(g.nodes[i])
		if err != nil {
			return nil, err
		}
		if d != nil {
			if t := strings.ToLower(d.Title); utf16Len(t) >= 3 {
				titles = append(titles, t)
			}
		}
	}
	a := r.s.Areas
	days, err := r.episodeDays()
	if err != nil {
		return nil, err
	}
	type hit struct {
		i     int
		day   string
		diary bool
	}
	var found []hit
	for _, e := range days {
		i, ok := g.index[e.path]
		// the inbox is an episode but not a day of anything
		if strings.HasPrefix(e.path, a.Inbox+"/") {
			continue
		}
		if !ok || e.day < from || e.day > to || isSubject[i] {
			continue
		}
		// a diary day that only logs a task of the subject («- 14:53 [[t-…]] …: completata») is about it too: one hop
		linked := false
		for _, ed := range g.adj[i] {
			if ed.meaning {
				continue
			}
			if isSubject[ed.to] {
				linked = true
				break
			}
			t, err := r.get(g.nodes[ed.to])
			if err != nil {
				return nil, err
			}
			if t != nil && t.Kind == KindTask {
				for _, f := range g.adj[ed.to] {
					if !f.meaning && isSubject[f.to] {
						linked = true
					}
				}
			}
			if linked {
				break
			}
		}
		d, err := r.get(e.path)
		if err != nil {
			return nil, err
		}
		body := ""
		if d != nil {
			body = d.Body
		}
		if !linked {
			lower := strings.ToLower(body)
			named := false
			for _, t := range titles {
				if strings.Contains(lower, t) {
					named = true
					break
				}
			}
			if !named {
				continue
			}
		}
		// a day folded into its week is brought by the week page
		at := i
		if folded := FrontMatter(body)["summarised"]; folded != "" {
			if w, ok := g.index[mdExt.ReplaceAllString(folded, "")+".md"]; ok {
				at = w
			}
		}
		dup := false
		for _, f := range found {
			dup = dup || f.i == at
		}
		if !dup {
			found = append(found, hit{at, e.day, strings.HasPrefix(e.path, a.Diary+"/")})
		}
	}
	// the diary days first, then the other episodes (task logs, which every task of the subject writes, would crowd
	// the days out by sharing today's date)
	sort.SliceStable(found, func(x, y int) bool {
		if found[x].diary != found[y].diary {
			return found[x].diary
		}
		return found[x].day > found[y].day
	})
	var out []int
	for _, f := range found[:min(max, len(found))] {
		out = append(out, f.i)
	}
	return out, nil
}

// nothingHere is whether the memory has nothing about the question. With a model, the nearest page found is far and none
// holds the question's rare words. With words alone, a short question needs most of its words on a seed; a longer one is
// said in other words than the page's, and needs a share of the rare ones. cover is how many words each seed holds.
func (run *recallRun) nothingHere(cover map[int]int) (bool, error) {
	w, terms := run.w, run.terms
	if len(terms) == 0 || w.FloorWords == 0 {
		return false, nil
	}
	if run.meaning {
		near, err := run.s.NearThreshold(run.ctx)
		if err != nil {
			return false, fmt.Errorf("recall: similar threshold: %w", err)
		}
		if !w.farFrom(run.nearest, 0, near) {
			return false, nil
		}
		share, _, err := run.rareShare()
		return w.farFrom(run.nearest, share, near), err
	}
	if len(terms) <= shortQuestion {
		for _, i := range run.seeds.keys {
			path := run.g.nodes[i]
			if float64(cover[i]) >= w.FloorWords*float64(len(terms)) || len(run.covered(namesOf(path, run.titleOf[path]))) > 0 {
				return false, nil
			}
		}
		return true, nil
	}
	share, named, err := run.rareShare()
	return share < w.FloorShare && !named, err
}

// farFrom is the floor with a model: cosine is the nearest page's, share how much of the question's rare words a page
// holds, near the account's threshold.
func (w RecallWeights) farFrom(cosine, share, near float64) bool {
	return cosine+w.FloorRare*share < near-w.FloorMeaning
}

// rareShare is the most of the question any page the search found holds, each word weighed by how rare it is in the memory
// (a common word that a page holds by chance says little), and whether a page is named by one of the question's rare words.
func (run *recallRun) rareShare() (share float64, named bool, err error) {
	terms := run.s.content(QuestionTerms(run.asked))
	forms := run.forms
	rarity, err := run.opts.Index.Rarity(run.ctx, terms, forms)
	if err != nil {
		return 0, false, err
	}
	// summed in the question's order: a map's would change the last digit from one call to the next
	total, rarest := 0.0, 0.0
	for _, t := range terms {
		total += rarity[t]
		rarest = math.Max(rarest, rarity[t])
	}
	if total == 0 {
		return 1, false, nil
	}
	for path := range run.pageScore {
		d, err := run.rc.get(path)
		if err != nil {
			return 0, false, err
		}
		if d == nil {
			continue
		}
		held, says := 0.0, coveredForms(Fold(d.Title+"\n"+d.Body), terms, forms)
		for _, t := range terms {
			if says[t] {
				held += rarity[t]
			}
		}
		share = math.Max(share, held/total)
		for t := range coveredForms(Fold(namesOf(path, d.Title)), terms, forms) {
			named = named || rarity[t] >= rareName*rarest
		}
	}
	return share, named, nil
}

// namesOf is the words a page is named by: its title, its folders and its file.
func namesOf(path, title string) string {
	return title + "\n" + strings.NewReplacer("/", " ", "-", " ", "_", " ").Replace(stripMD(path))
}

// seedable: whether a page the search found may be a seed. The inbox is notes waiting for their page, never an
// answer; an episode (a diary day, a task's log) runs over many subjects, so its meaning sits near many questions:
// it seeds only when the words found it too.
func seedable(path string, kind Kind, words bool, inbox string) bool {
	if strings.HasPrefix(path, inbox+"/") {
		return false
	}
	return kind != KindEpisode || words
}

// nodeKinds are the kinds of the pages that are nodes of the graph and their titles.
func (r *recaller) nodeKinds() (map[string]Kind, map[string]string, error) {
	rows, err := r.s.db.QueryContext(r.ctx, `select path, title, kind from docs
		where deleted = 0 and (path not like 'tasks/%' or kind in ('task', 'episode')) order by path`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	kinds, titles := map[string]Kind{}, map[string]string{}
	for rows.Next() {
		var p, t string
		var k sql.NullString
		if err := rows.Scan(&p, &t, &k); err != nil {
			return nil, nil, err
		}
		kinds[p], titles[p] = Kind(k.String), t
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// a page's other names weigh as its title does; the titles here only match, they are never shown
	akas, err := r.s.akas(r.ctx)
	if err != nil {
		return nil, nil, err
	}
	for p, a := range akas {
		if t, ok := titles[p]; ok {
			titles[p] = NamesOf(t, a)
		}
	}
	return kinds, titles, nil
}

// cachedGraph is a graph with what it was built from: the version of the writes, the weights, and the day (a relation
// that ended is judged against it).
type cachedGraph struct {
	ver   dbState
	w8    RecallWeights
	today string
	g     *graph
	// what recall derives from the same pages, read once per graph: nil until asked for
	kinds  map[string]Kind
	titles map[string]string
	kids   map[int][]int
	// the record pages, read with the graph: they change with the same writes
	records map[string]string
}

// hitOf is the cache entry of a graph this store handed out, nil for any other.
func (s *Store) hitOf(g *graph) *cachedGraph {
	if h := s.graphHit; h != nil && h.g == g {
		return h
	}
	return nil
}

// nodeKindsOf is nodeKinds, kept with the graph it belongs to. Callers only read the maps.
func (r *recaller) nodeKindsOf(g *graph) (map[string]Kind, map[string]string, error) {
	s := r.s
	s.graphMu.Lock()
	if h := s.hitOf(g); h != nil && h.kinds != nil {
		defer s.graphMu.Unlock()
		return h.kinds, h.titles, nil
	}
	s.graphMu.Unlock()
	kinds, titles, err := r.nodeKinds()
	if err != nil {
		return nil, nil, err
	}
	s.graphMu.Lock()
	if h := s.hitOf(g); h != nil {
		h.kinds, h.titles = kinds, titles
	}
	s.graphMu.Unlock()
	return kinds, titles, nil
}

// childrenFor is childrenOf, kept with the graph it belongs to (the kinds are the graph's too).
func (r *recaller) childrenFor(g *graph, kindOf map[string]Kind) (map[int][]int, error) {
	s := r.s
	s.graphMu.Lock()
	if h := s.hitOf(g); h != nil && h.kids != nil {
		defer s.graphMu.Unlock()
		return h.kids, nil
	}
	s.graphMu.Unlock()
	kids, err := r.childrenOf(g, kindOf)
	if err != nil {
		return nil, err
	}
	s.graphMu.Lock()
	if h := s.hitOf(g); h != nil {
		h.kids = kids
	}
	s.graphMu.Unlock()
	return kids, nil
}

// recordsFor is recordPages, kept with the graph it belongs to. Callers only read the map.
func (r *recaller) recordsFor(g *graph) (map[string]string, error) {
	s := r.s
	s.graphMu.Lock()
	if h := s.hitOf(g); h != nil && h.records != nil {
		defer s.graphMu.Unlock()
		return h.records, nil
	}
	s.graphMu.Unlock()
	records, err := r.recordPages()
	if err != nil {
		return nil, err
	}
	s.graphMu.Lock()
	if h := s.hitOf(g); h != nil {
		h.records = records
	}
	s.graphMu.Unlock()
	return records, nil
}

// dbState says which state of the database a cache entry was built from: this process's own writes, and the commits
// the database saw from other connections (zero on a single-connection database, which only this process writes).
//
// data_version is a counter of one connection: gen says which probe connection it came from, so a new probe's
// counter cannot be taken for an old one's. doubt is the time when the state could not be read: it never repeats.
type dbState struct{ local, disk, gen, doubt uint64 }

// Close releases the connection kept for the data_version probe; the store still works after it (a probe is opened
// again on the next recall).
func (s *Store) Close() error {
	s.verMu.Lock()
	defer s.verMu.Unlock()
	return s.dropProbe()
}

// dropProbe closes the probe connection and starts a new generation; verMu is held.
func (s *Store) dropProbe() error {
	s.verGen++
	if s.verConn == nil {
		return nil
	}
	err := s.verConn.Close()
	s.verConn = nil
	return err
}

// graphStamp reads the state before a build, so a write that lands during it leaves the entry stale. When the
// data_version cannot be read (the context is done, no connection, a failed query) the state is the time, so
// nothing is ever served from cache on a doubt.
func (s *Store) graphStamp(ctx context.Context) dbState {
	st := dbState{local: s.graphVer.Load()}
	if s.db.Stats().MaxOpenConnections == 1 {
		return st
	}
	doubt := func() dbState { st.doubt = uint64(time.Now().UnixNano()); return st }
	if ctx.Err() != nil {
		return doubt()
	}
	s.verMu.Lock()
	defer s.verMu.Unlock()
	if s.verConn == nil {
		c, err := s.db.Conn(ctx)
		if err != nil {
			return doubt()
		}
		s.verGen++
		s.verConn = c
	}
	st.gen = s.verGen
	if err := s.verConn.QueryRowContext(ctx, "pragma data_version").Scan(&st.disk); err != nil {
		s.dropProbe()
		return doubt()
	}
	return st
}

// graphChanged is called after every commit that can change the graph: a page, its links, the similarity rows.
func (s *Store) graphChanged() { s.graphVer.Add(1) }

// graph is loadGraph, kept until a write changes it: the graph is only read (withoutSiblings copies), and rebuilding
// it reads every page, link and similarity row. The version is read before the load, so a write that lands during it
// leaves the entry already stale.
func (r *recaller) graph(w8 RecallWeights, today string) (*graph, error) {
	s := r.s
	ver := s.graphStamp(r.ctx)
	s.graphMu.Lock()
	if h := s.graphHit; h != nil && h.ver == ver && h.w8 == w8 && h.today == today {
		s.graphMu.Unlock()
		return h.g, nil
	}
	s.graphMu.Unlock()
	g, err := r.loadGraph(w8, today)
	if err != nil {
		return nil, err
	}
	s.graphMu.Lock()
	s.graphHit = &cachedGraph{ver: ver, w8: w8, today: today, g: g}
	s.graphMu.Unlock()
	return g, nil
}

// loadGraph is the pages and their edges, both ways, links resolved. The tasks are nodes too: reached
// through their relations, not found by words, and ranked down once closed.
func (r *recaller) loadGraph(w8 RecallWeights, today string) (*graph, error) {
	paths, err := r.pairs(`select path, '' from docs
		where deleted = 0 and (path not like 'tasks/%' or kind in ('task', 'episode')) order by path`)
	if err != nil {
		return nil, err
	}
	g := &graph{index: map[string]int{}}
	for i, p := range paths {
		g.nodes = append(g.nodes, p[0])
		g.index[p[0]] = i
	}
	g.adj = make([][]edge, len(g.nodes))
	resolve, err := r.s.Resolver(r.ctx)
	if err != nil {
		return nil, err
	}
	type best struct {
		w       float64
		rel     string
		meaning bool
	}
	var keys [][2]int
	bests := map[[2]int]best{}
	// a relation that ended (`(fino al 2026-09)`) keeps its line on the page but stops spreading activation
	ended := map[string]bool{}
	pages, _, err := r.s.sayings(r.ctx)
	if err != nil {
		return nil, err
	}
	for p, x := range pages {
		for _, e := range x.noted {
			if EndedBefore(e.Note, today) {
				ended[p+"\n"+e.Rel+"\n"+e.Target] = true
			}
		}
	}
	rows, err := r.s.db.QueryContext(r.ctx, "select src, dst, rel from links order by src, dst, rel")
	if err != nil {
		return nil, err
	}
	type link struct{ src, dst, rel string }
	var links []link
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.src, &l.dst, &l.rel); err != nil {
			rows.Close()
			return nil, err
		}
		links = append(links, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, l := range links {
		a, ok := g.index[l.src]
		dst := resolve(l.dst)
		b, ok2 := g.index[dst]
		if !ok || dst == "" || !ok2 || a == b {
			continue
		}
		if l.rel != "" && ended[l.src+"\n"+l.rel+"\n"+l.dst] {
			continue
		}
		key := [2]int{min(a, b), max(a, b)}
		w := w8.WLink
		if l.rel != "" {
			w = w8.WRel
		}
		cur, seen := bests[key]
		// one edge per pair: the strongest of the links between them
		if !seen {
			keys = append(keys, key)
		}
		if !seen || w > cur.w {
			bests[key] = best{w: w, rel: l.rel}
		}
	}
	weights, err := r.s.db.QueryContext(r.ctx, "select src, dst, w from similar order by src, dst")
	if err != nil {
		return nil, err
	}
	defer weights.Close()
	for i := 0; weights.Next(); i++ {
		var s, d string
		var w float64
		if err := weights.Scan(&s, &d, &w); err != nil {
			return nil, err
		}
		a, ok := g.index[s]
		b, ok2 := g.index[d]
		if !ok || !ok2 || a == b {
			continue
		}
		key := [2]int{min(a, b), max(a, b)}
		// a link between the same two pages wins: what a writer wrote says more than the core's guess
		if _, seen := bests[key]; !seen {
			keys = append(keys, key)
			bests[key] = best{w: w8.WMeaning * w, meaning: true}
		}
	}
	for _, key := range keys {
		e := bests[key]
		g.adj[key[0]] = append(g.adj[key[0]], edge{to: key[1], w: e.w, rel: e.rel, meaning: e.meaning})
		g.adj[key[1]] = append(g.adj[key[1]], edge{to: key[0], w: e.w, rel: e.rel, meaning: e.meaning})
	}
	return g, weights.Err()
}

// RecallPage is a page of the pack, in full.
type RecallPage struct {
	Path  string
	Title string
	// Kind is "" for a page that has none.
	Kind Kind
	// By is who wrote the page's live revision.
	By   string
	Body string
	// Cut says the body was cut to the budget: memory.read has the rest.
	Cut bool
	// Near is a page past the ones in full: whole when it is short, else the passage the search found in it, with Cut set.
	Near bool
	// Origin and Checked are what the page says of where it comes from and when it was last checked; Expired is its until
	// when that day is past. All empty for a page that says none.
	Origin, Checked, Expired string
	// Passages are, for a collection's source page (its hub), its best passages for the query.
	Passages []Passage
}

// RecallRelated is a page of the pack by its path and title alone: what it says is a memory_read away.
type RecallRelated struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	// Kind is "" for a page that has none; it is not sent.
	Kind Kind `json:"-"`
}

// RecallAnswer is what recall returns.
type RecallAnswer struct {
	Query   string
	Pages   []RecallPage
	Related []RecallRelated
	// Documents are the passages of documents that lead the pack, one per document.
	Documents []Passage
	// Tokens is the pack's size, in the same rough tokens as the budget.
	Tokens  int
	Meaning bool
	Notes   []string
}

// RecallOptions of a recall; the zero value of each field means its default.
type RecallOptions struct {
	// Index is the search whose hits are the seeds; required for a query (an empty query is the core and needs none).
	Index *search.Index
	// Budget is the pack's size in tokens (2000), held between 300 and 12000.
	Budget   int
	Embedder search.Embedder
	// Now is the clock for the questions of time and for the relations that ended (the current time).
	Now time.Time
	// Zone is the account's zone, which decides the day a page's until is compared with; the zone of Now when nil.
	Zone *time.Location
	// TaskGroups says, per task page, the group it is in ("active", "closed"…): the active ones seed the core and the
	// closed ones weigh little. Nil: no task has a group.
	TaskGroups func(ctx context.Context) (map[string]string, error)
	// Weights replace DefaultRecallWeights; nil: the defaults. Only the evaluation sets it.
	Weights *RecallWeights
	// Trace, when set, is filled with why each page came in or stayed out. Only the evaluation sets it.
	Trace *RecallTrace
}

// nameWords is the longest page name looked for inside a question, in words, and nameScan how far into it the names are
// looked for: the runs of words grow with the square of the question. questionTerms is the most content words of one: a text
// pasted whole says what it is about well before its end.
const nameWords, nameScan, questionTerms = 12, 400, 120

// nameCandidates are the page names a query may be: the whole of it when it reads like a name, then the runs of two or
// more of its words, longest first (one word of a longer question names a page too often by chance).
func nameCandidates(q string) []string {
	var out []string
	if namedRe.MatchString(q) {
		out = append(out, strings.ToLower(spaces.ReplaceAllString(q, "-")))
	}
	words := wordsOf(q)
	words = words[:min(len(words), nameScan)]
	for n := min(len(words)-1, nameWords); n >= 2; n-- {
		for i := 0; i+n <= len(words); i++ {
			out = append(out, strings.Join(words[i:i+n], "-"))
		}
	}
	return out
}

var namedRe = regexp.MustCompile(`^[\p{L}\p{N}\s/_.-]{1,80}$`)
var linkText = regexp.MustCompile(`\[\[[^\]]*\]\]`)

// Recall answers what the memory holds about query within the budget. It runs in stages, each a method of recallRun:
// seeds (from the question or from the core), then activation and ranking, then the pack's assembly under the budget.
func (s *Store) Recall(ctx context.Context, query string, opts RecallOptions) (RecallAnswer, error) {
	run, err := s.newRecallRun(ctx, query, opts)
	if err != nil {
		return RecallAnswer{}, err
	}
	if run.q != "" {
		err = run.seedsFromQuestion()
	} else {
		err = run.seedsFromCore()
	}
	if err != nil {
		return RecallAnswer{}, err
	}
	if run.seeds.size() == 0 {
		return run.documentsOnly(), nil
	}
	order, err := run.rank()
	if err != nil {
		return RecallAnswer{}, err
	}
	return run.assemble(order)
}

// recallRun is the state one Recall carries from stage to stage.
type recallRun struct {
	s      *Store
	ctx    context.Context
	opts   RecallOptions
	rc     *recaller
	w      RecallWeights
	budget int
	q      string
	g      *graph
	// window is the time a question of time speaks of, asked the question without it, isPast whether it looks back
	window *timeWin
	asked  string
	isPast bool
	// today is the day a page's until is compared with: one that ended before it weighs as a superseded page does
	today string
	terms []string
	// forms are, for a term the memory does not hold as it is written, the other forms of it that it does; looked for once,
	// since each word reads a part of the memory's vocabulary
	forms map[string][]string

	kindOf    map[string]Kind
	titleOf   map[string]string
	episodeAt map[string]bool
	groups    map[string]string

	seeds *seedSet
	// the window's episodes about the subject, most recent first: they reach the pack before a hub's many neighbours
	inWindow []int
	// the page the query names, which leads the pack whatever its neighbours weigh
	pinned int
	// hub → its children the question asks for; and the hubs whose other children get no activation from them
	lift map[int][]int
	cuts []siblingCut
	// the passages of documents that lead the pack, and the best one's score over the best page's (0 when not both)
	documents        []Passage
	docLead, docBest float64
	meaning          bool
	meaningMissing   bool
	notes            []string
	// the search's own score of each page, as a passage's is: the coverage share only shapes the seeds, and a document
	// is weighed against a page by what the search gave both
	pageScore map[string]float64
	// the seeds the meaning also found; the others only the words did
	byMeaning map[int]bool
	// the seeds in the order the search found them, and the ones dropped for want of a link though the meaning found them:
	// too weak to spread to their neighbours, they may still be what answers
	foundOrder []int
	// the archived pages that give way to a live one, once asked for (outOfDate)
	old    map[int]bool
	strays map[int]bool
	// the cosine of the nearest page the search found, 0 when no model answered
	nearest float64
	// the best passage the search found in each page: what answers the question, where the page's opening only says what the
	// page is
	cited map[string]search.Citation

	// the diary days the pack holds past the pages in full
	episodes int

	// per page: how many of the query's words it holds, and which of them it says itself
	held      map[int]int
	saidCache map[int]map[string]bool
}

// newRecallRun reads the options and the graph: what every stage needs before the first seed.
func (s *Store) newRecallRun(ctx context.Context, query string, opts RecallOptions) (*recallRun, error) {
	run := &recallRun{s: s, ctx: ctx, opts: opts, rc: s.recaller(ctx), w: DefaultRecallWeights}
	if opts.Weights != nil {
		run.w = *opts.Weights
	}
	run.budget = max(300, min(cmp.Or(opts.Budget, usualBudget), 12000))
	run.q = search.Question(query)
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	run.today = dayOf(now)
	if opts.Zone != nil {
		run.today = dayOf(now.In(opts.Zone))
	}
	var err error
	if run.g, err = run.rc.graph(run.w, dayOf(now)); err != nil {
		return nil, err
	}
	run.seeds = newSeeds()
	run.pinned = noSeed
	if run.q != "" {
		run.window = timeWindow(run.q, now)
	}
	run.asked = run.q
	if run.window != nil && run.window.Rest != "" {
		run.asked = run.window.Rest
	}
	run.isPast = aboutPast(run.q, now)
	run.terms = run.s.content(contentTerms(run.asked))
	run.lift = map[int][]int{}
	run.pageScore = map[string]float64{}
	run.byMeaning, run.strays = map[int]bool{}, map[int]bool{}
	run.cited = map[string]search.Citation{}
	run.held = map[int]int{}
	run.saidCache = map[int]map[string]bool{}
	if run.kindOf, run.titleOf, err = run.rc.nodeKindsOf(run.g); err != nil {
		return nil, err
	}
	run.episodeAt = map[string]bool{}
	for p, k := range run.kindOf {
		if k == KindEpisode {
			run.episodeAt[p] = true
		}
	}
	if opts.TaskGroups != nil {
		if run.groups, err = opts.TaskGroups(ctx); err != nil {
			return nil, err
		}
	}
	return run, nil
}

// seedsFromQuestion is the seeds of a question: the search's hits, the page the question names, then the prunings that
// keep a seed only when it is evidence, and the lifts and cuts that make the activation follow what is asked for.
func (run *recallRun) seedsFromQuestion() error {
	if run.opts.Index == nil {
		return errNoIndex
	}
	var err error
	if run.forms, err = run.opts.Index.Forms(run.ctx, run.terms); err != nil {
		return err
	}
	for _, t := range run.terms {
		if f, ok := run.forms[t]; ok {
			run.forms[Fold(t)] = f // rareShare asks for its words without accents
		}
	}
	if err := run.searchSeeds(); err != nil {
		return err
	}
	if err := run.seedStage("name", run.nameSeed); err != nil {
		return err
	}
	if err := run.pruneSeeds(); err != nil {
		return err
	}
	if err := run.seedStage("focus", run.focusHubs); err != nil {
		return err
	}
	if err := run.seedStage("lift", run.liftChildren); err != nil {
		return err
	}
	if run.window != nil {
		return run.seedStage("window", run.windowSeeds)
	}
	return nil
}

// seedStage runs a stage that changes the seeds and, when the evaluation traces the recall, says what it changed.
func (run *recallRun) seedStage(name string, f func() error) error {
	before := run.seedWeights()
	err := f()
	run.traceSeeds(name, before)
	return err
}

// covered are the question's words a text holds, in the forms the memory knows them in.
func (run *recallRun) covered(text string) map[string]bool {
	return coveredForms(text, run.terms, run.forms)
}

// coverOf is how many of the query's words the page holds.
func (run *recallRun) coverOf(i int) (int, error) {
	if c, ok := run.held[i]; ok {
		return c, nil
	}
	d, err := run.rc.get(run.g.nodes[i])
	if err != nil {
		return 0, err
	}
	c := 0
	if d != nil {
		c = len(run.covered(d.Title + "\n" + d.Body))
	}
	run.held[i] = c
	return c, nil
}

// said is the question's words a page says itself: a hub names its children in links, and those names are not what it
// says.
func (run *recallRun) said(i int) (map[string]bool, error) {
	if m, ok := run.saidCache[i]; ok {
		return m, nil
	}
	d, err := run.rc.get(run.g.nodes[i])
	if err != nil {
		return nil, err
	}
	m := map[string]bool{}
	if d != nil {
		m = run.covered(d.Title + "\n" + linkText.ReplaceAllString(d.Body, " "))
	}
	run.saidCache[i] = m
	return m, nil
}

// akaOf is the query's words the hub's aka holds; none when FolderAka is off.
func (run *recallRun) akaOf(hub int) (map[string]bool, error) {
	if run.w.FolderAka == 0 {
		return nil, nil
	}
	d, err := run.rc.get(run.g.nodes[hub])
	if err != nil || d == nil {
		return nil, err
	}
	return inheritedTerms(Aka(d.Body), run.terms, run.forms), nil
}

// inheritedTerms are the query's terms that a hub's aka holds (as coveredTerms reads a page).
func inheritedTerms(hubAka []string, terms []string, forms map[string][]string) map[string]bool {
	out := map[string]bool{}
	for _, a := range hubAka {
		for t := range coveredForms(a, terms, forms) {
			out[t] = true
		}
	}
	return out
}

// folderChild: the hub x.md holds the pages x/*.md (folderRe), its immediate folder and no deeper.
func folderChild(hub, child string) bool {
	m := folderRe.FindStringSubmatch(child)
	return m != nil && m[1]+".md" == hub
}

func (run *recallRun) saidN(i int) (int, error) { m, err := run.said(i); return len(m), err }

// searchSeeds runs the search and turns its hits into seeds, the documents that lead the pack and the cited passages.
func (run *recallRun) searchSeeds() error {
	w, g := run.w, run.g
	found, err := run.opts.Index.Search(run.ctx, run.asked, search.Options{
		Limit: w.Seeds, Embedder: run.opts.Embedder, Citations: 1, Timeout: meaningTimeout, Forms: run.forms,
	})
	if err != nil {
		return err
	}
	run.meaning = found.Meaning
	// a model that was asked and did not answer, or has not seen every chunk, leaves the nearness out of the seeds:
	// the words floor alone would then call a question unanswerable for a lack the memory does not have
	run.meaningMissing = run.opts.Embedder != nil && (!found.Meaning || found.Waiting > 0)
	for _, r := range found.Results {
		if r.Document == nil && len(r.Citations) > 0 {
			run.cited[r.Path] = r.Citations[0]
		}
	}
	run.notes = append(run.notes, found.Notes...)
	terms := run.terms
	// a hit counts for the share of the query's words its page holds: the words' frequency in the page decided the
	// search's rank, and a page that says one of them twenty times is not the one that says most of them
	counted := func(r search.Result) (float64, error) {
		i, ok := g.index[r.Path]
		if !ok || len(terms) < 2 {
			return r.Score, nil
		}
		c, err := run.coverOf(i)
		return r.Score * (1 - w.CoverageWeight*(1-float64(c)/float64(len(terms)))), err
	}
	inbox := run.s.Areas.Inbox
	scores := make([]float64, len(found.Results))
	top, topScore, docTop, pageHits := 0.0, 0.0, 0.0, 0
	for k, r := range found.Results {
		if r.Document != nil {
			docTop = math.Max(docTop, r.Score)
			continue
		}
		pageHits++
		run.pageScore[r.Path] = r.Score
		if r.Cosine != nil {
			run.nearest = math.Max(run.nearest, *r.Cosine)
		}
		topScore = math.Max(topScore, r.Score)
		if scores[k], err = counted(r); err != nil {
			return err
		}
		if i, ok := g.index[r.Path]; ok {
			d, err := run.rc.get(g.nodes[i])
			if err != nil {
				return err
			}
			if d != nil && (isSuperseded(d.Body) || FactsOf(d.Body).ExpiredOn(run.today) != "") {
				scores[k] *= supersededShare
			}
		}
		top = math.Max(top, scores[k])
	}
	if top == 0 {
		top = 1
	}
	// the best document passage's score over the best page's, when the search found both
	// pages the search did not return have pageScore 0, so a leading document keeps them out of full (they stay as related lines)
	if pageHits > 0 && docTop > 0 && topScore > 0 {
		run.docLead = docTop / topScore
		run.docBest = docTop
	}
	// a document is shown when its passage holds docFloorWords of the query's words (stricter than the memory's own
	// floor: three of five words are the generic ones, «stato» and «prossimi passi», of another project's file), or
	// when it is the best hit of all (then it was found by meaning). The search's
	// score cannot tell them apart: it is a rank fusion, 1/61 and 1/62 for the first two hits of the same list.
	bestHit := math.Max(topScore, docTop)
	for _, r := range found.Results {
		if r.Document == nil || len(run.documents) == docsMax || len(r.Citations) == 0 {
			continue
		}
		p := PassageOf(r, r.Citations[0], passageTokens)
		if len(terms) >= 2 && r.Score < bestHit &&
			float64(len(run.covered(p.Title+"\n"+p.Text))) < docFloorWords*float64(len(terms)) {
			continue
		}
		run.documents = append(run.documents, *p)
	}
	tr := run.opts.Trace
	for k, r := range found.Results {
		if r.Document != nil {
			continue
		}
		if scores[k] < w.SeedMin*top {
			tr.add("search", r.Path, "dropped", "found, but its score %.4f is under SeedMin (%.2f) of the best %.4f", scores[k], w.SeedMin, top)
			continue
		}
		i, ok := g.index[r.Path]
		if !ok || !seedable(r.Path, run.kindOf[r.Path], r.Words, inbox) {
			tr.add("search", r.Path, "dropped", "found, but not seedable (a page of the inbox or of a kind that does not seed)")
			continue
		}
		by := "words"
		if r.Meaning {
			by = "meaning"
		}
		run.foundOrder = append(run.foundOrder, i)
		tr.add("search", r.Path, "seed", "weight %.2f, found by %s", scores[k]/top, by)
		run.seeds.set(i, scores[k]/top)
		if r.Meaning {
			run.byMeaning[i] = true
		}
	}
	return nil
}

// nameSeed makes a seed of the page the query names, as strongly as from the best hit: the whole query is the name, or
// else the longest run of its words that is (a page «Nome progetto» in «scadenza del nome progetto»).
func (run *recallRun) nameSeed() error {
	q, g, seeds := run.q, run.g, run.seeds
	resolve, err := run.s.Resolver(run.ctx)
	if err != nil {
		return err
	}
	for k, name := range nameCandidates(q) {
		if p := resolve(name); p != "" {
			if ni, ok := g.index[p]; ok {
				lead := 1.0
				if k > 0 || !namedRe.MatchString(q) {
					lead = namedInside
				}
				seeds.set(ni, math.Max(lead, seeds.w[ni]))
				// only a query that is the name leads whatever its neighbours weigh; a name inside a longer question
				// is a seed like any other, so the specific child the question asks for still beats its hub
				if k == 0 && namedRe.MatchString(q) {
					run.pinned = ni
				}
				break
			}
		}
	}
	return nil
}

// pruneSeeds drops the seeds that are not evidence: those that hold part of the question's words and no link to a
// stronger seed, and all of them when the memory has nothing about the question.
func (run *recallRun) pruneSeeds() error {
	w, g := run.w, run.g
	terms := run.terms
	cover := map[int]int{}
	var err error
	for _, i := range run.seeds.keys {
		if cover[i], err = run.coverOf(i); err != nil {
			return err
		}
	}
	// an archived page repeats what the live one says, often with more of the question's words: it is no reason to drop it
	old, err := run.outOfDate()
	if err != nil {
		return err
	}
	for i, c := range cover {
		if c >= len(terms) && old[i] {
			cover[i] = len(terms) - 1
		}
	}
	before := run.seedWeights()
	if len(terms) > 1 {
		run.seeds = dropPartial(g, run.seeds, cover, len(terms), run.byMeaning, run.pinned)
	}
	run.traceSeeds("prune:partial", before)
	before = run.seedWeights()
	// strong is measured on the live pages: an archived one the words like best would make them all look weak, and so would
	// one of the web, which a chat may be told to fill with a question's words
	all, strong, best, web := run.seeds, w.Strong, 0.0, 0.0
	for _, i := range all.keys {
		switch {
		case old[i]:
		case FromTheWeb(g.nodes[i]):
			web = math.Max(web, all.w[i])
		default:
			best = math.Max(best, all.w[i])
		}
	}
	best = cmp.Or(best, web)
	if best > 0 {
		strong *= math.Min(1, best)
	}
	run.seeds = dropStranded(g, run.seeds, run.pinned, strong, cover)
	for _, i := range all.keys {
		if run.byMeaning[i] && !run.seeds.has(i) {
			run.strays[i] = true
		}
	}
	run.traceSeeds("prune:stranded", before)
	// a question the memory has nothing about: the best weak hit is still not an answer. Not for a question of
	// time (its words are «cambiato», «settimana»: the episodes answer)
	if run.pinned == noSeed && run.window == nil && run.seeds.size() > 0 && !run.meaningMissing {
		nothing, err := run.nothingHere(cover)
		if err != nil {
			return err
		}
		if nothing {
			before = run.seedWeights()
			run.seeds = newSeeds()
			run.traceSeeds("prune:floor", before)
			run.notes = append(run.notes, "nothing relevant")
		}
	}
	return nil
}

// focusHubs cuts a seed hub's plain links to pages that hold less of the question than a page written-linked to it.
func (run *recallRun) focusHubs() error {
	g, seeds := run.g, run.seeds
	if run.w.HubFocus == 0 || len(run.terms) <= 1 {
		return nil
	}
	// a page written link to a seed hub that holds more of the question than the hub is what is asked for: the
	// hub's plain links to pages that hold less are its table of contents, not answers
	for _, hub := range append([]int(nil), seeds.keys...) {
		if hub == run.pinned || run.episodeAt[g.nodes[hub]] {
			continue
		}
		own, err := run.saidN(hub)
		if err != nil {
			return err
		}
		bar := 0
		better := false
		for _, e := range g.adj[hub] {
			if e.meaning || !seeds.has(e.to) {
				continue
			}
			n, err := run.saidN(e.to)
			if err != nil {
				return err
			}
			if n > own {
				better = true
				bar = max(bar, n)
			}
		}
		if !better {
			continue
		}
		var drop []int
		for _, e := range g.adj[hub] {
			if e.meaning || e.rel != "" || seeds.has(e.to) {
				continue
			}
			n, err := run.saidN(e.to)
			if err != nil {
				return err
			}
			if n < bar {
				drop = append(drop, e.to)
			}
		}
		if len(drop) > 0 {
			run.cuts = append(run.cuts, siblingCut{hub: hub, kids: drop})
		}
	}
	return nil
}

// liftChildren is the specific question: a seed hub's child that holds a query word the hub lacks leads it, and the
// hub's other children are left out.
func (run *recallRun) liftChildren() error {
	w, g, seeds := run.w, run.g, run.seeds
	if w.ChildPrefer == 0 || len(run.terms) == 0 || seeds.size() == 0 || run.meaningMissing {
		return nil
	}
	// a specific question: a hub's child that holds a query word the hub lacks is what is asked for; the hub's
	// other children are not, and a hub far under the best seed does not hand its activation to any of its
	// children
	top := 0.0
	for _, i := range seeds.keys {
		top = math.Max(top, seeds.w[i])
	}
	kids, err := run.rc.childrenFor(g, run.kindOf)
	if err != nil {
		return err
	}
	old, err := run.outOfDate()
	if err != nil {
		return err
	}
	// the seeds as they stand before the lifts below (search results, name-resolved and pinned pages)
	bySearch := map[int]bool{}
	for _, i := range seeds.keys {
		bySearch[i] = true
	}
	for _, hub := range append([]int(nil), seeds.keys...) {
		weight := seeds.w[hub]
		all := kids[hub]
		if all == nil || hub == run.pinned || run.episodeAt[g.nodes[hub]] {
			continue
		}
		has, err := run.said(hub)
		if err != nil {
			return err
		}
		inherit, err := run.akaOf(hub)
		if err != nil {
			return err
		}
		var extra []int
		// the words a folder child holds through the hub's aka, for the children the search missed
		viaAka := map[int]int{}
		for _, k := range all[:min(childrenMax, len(all))] {
			// an archived child with a live page on its subject does not stand for it
			if old[k] {
				continue
			}
			// only a child the search found itself: a word the hub lacks in a child nothing else pointed to is
			// no evidence that the question is about that child. The exception is a folder child of a hub whose
			// aka the question holds: the child never says the hub's other name, so the question's other words
			// are what it can hold.
			if !bySearch[k] {
				if len(inherit) == 0 || !folderChild(g.nodes[hub], g.nodes[k]) {
					continue
				}
				sk, err := run.said(k)
				if err != nil {
					return err
				}
				own, lacking := 0, false
				for t := range sk {
					if !inherit[t] {
						own++
						lacking = lacking || !has[t]
					}
				}
				if lacking && own == len(run.terms)-len(inherit) {
					extra = append(extra, k)
					viaAka[k] = own + len(inherit)
				}
				continue
			}
			sk, err := run.said(k)
			if err != nil {
				return err
			}
			for t := range sk {
				if !has[t] {
					extra = append(extra, k)
					break
				}
			}
		}
		// among them the ones that hold the most of the question: a sibling that shares one stray word is no answer.
		// A child brought in by the aka counts as holding every term, so a less specific sibling the search found is
		// dropped next to it, by design.
		best := 0
		count := func(k int) int {
			if n, ok := viaAka[k]; ok {
				return n
			}
			n, _ := run.saidN(k)
			return n
		}
		for _, k := range extra {
			best = max(best, count(k))
		}
		var specific []int
		for _, k := range extra {
			if count(k) == best {
				specific = append(specific, k)
			}
		}
		if len(specific) > 0 {
			run.lift[hub] = specific
			// the question is about this hub: its other children are not what is asked for. A hub far under the
			// best seed is no subject of the question, and a child the search itself found keeps its own score.
			if weight/top >= w.ChildSpread {
				for _, k := range all {
					if !slices.Contains(specific, k) && k != run.pinned {
						seeds.del(k)
					}
				}
			}
			for _, k := range specific {
				share := childShare
				if _, ok := viaAka[k]; ok {
					share = w.FolderAka
				}
				seeds.set(k, math.Max(seeds.w[k], weight*share))
			}
		}
		if len(specific) > 0 || weight/top < w.ChildSpread {
			run.cuts = append(run.cuts, siblingCut{hub: hub, kids: all, keep: specific})
		}
	}
	return nil
}

// windowSeeds seeds what happened in the window about the subject: its episodes, whatever else the words found.
func (run *recallRun) windowSeeds() error {
	g, seeds := run.g, run.seeds
	var subjects []int
	for _, i := range seeds.keys {
		if !run.episodeAt[g.nodes[i]] {
			subjects = append(subjects, i)
		}
	}
	// …and the pages named by the question, even when the words ranked another page above them: the titles
	// that hold most of the question's words, then the shortest: «Kedalio» before «Kedalio: …»
	type titled struct{ i, held, len int }
	var named []titled
	for i, path := range g.nodes {
		if k := run.kindOf[path]; k == KindEpisode || k == KindTask || slices.Contains(subjects, i) {
			continue
		}
		title := run.titleOf[path]
		if h := len(run.covered(title)); h > 0 {
			named = append(named, titled{i, h, utf16Len(title)})
		}
	}
	sort.SliceStable(named, func(x, y int) bool {
		if named[x].held != named[y].held {
			return named[x].held > named[y].held
		}
		return named[x].len < named[y].len
	})
	for _, n := range named[:min(subjectsMax, len(named))] {
		subjects = append(subjects, n.i)
	}
	eps, err := run.rc.episodesIn(g, subjects, run.window.From, run.window.To, run.w.RecentEpisodes)
	if err != nil {
		return err
	}
	for _, i := range eps {
		seeds.set(i, run.w.RecentSeed)
		run.inWindow = append(run.inWindow, i)
	}
	return nil
}

// seedsFromCore is the seeds of an empty query: the pages about the owner, the work in hand, then what changed lately.
func (run *recallRun) seedsFromCore() error {
	g, seeds, s, ctx := run.g, run.seeds, run.s, run.ctx
	// the core: the pages about the owner, then what changed lately
	self, err := s.List(ctx, s.Areas.Self+"/", ListOpts{Limit: 10})
	if err != nil {
		return err
	}
	for _, d := range self {
		if i, ok := g.index[d.Path]; ok {
			seeds.set(i, 1)
		}
	}
	// the work in hand: the tasks being done now (the open and paused ones are reached through what they are about)
	active := make([]string, 0, len(run.groups))
	for p, grp := range run.groups {
		if grp == "active" {
			active = append(active, p)
		}
	}
	sort.Strings(active)
	for _, p := range active {
		if i, ok := g.index[p]; ok {
			seeds.set(i, 0.3)
		}
	}
	lately, err := s.List(ctx, "", ListOpts{Limit: 30})
	if err != nil {
		return err
	}
	k := 0
	for _, d := range lately {
		if d.Kind == KindEpisode {
			continue
		}
		if k == 8 {
			break
		}
		if i, ok := g.index[d.Path]; ok && !seeds.has(i) {
			seeds.set(i, 0.5/float64(k+1))
		}
		k++
	}
	return nil
}

// documentsOnly is the answer when no page seeds: the documents that lead, if any, and nothing else.
func (run *recallRun) documentsOnly() RecallAnswer {
	used := 0
	for _, d := range run.documents {
		used += d.cost()
	}
	return RecallAnswer{Query: run.q, Pages: []RecallPage{}, Related: []RecallRelated{}, Documents: run.documents, Tokens: used,
		Meaning: run.meaning, Notes: run.notes}
}

// rank spreads the seeds over the graph and orders the pages it reached: the pinned page first, then by activation
// weighed by title, kind and state.
func (run *recallRun) rank() ([]int, error) {
	w, g, rc := run.w, run.g, run.rc
	r := activate(withoutSiblings(g, run.cuts), run.seeds, w.Damping, iterations)
	var days map[string]string
	if run.window != nil {
		eds, err := rc.episodeDays()
		if err != nil {
			return nil, err
		}
		days = map[string]string{}
		for _, e := range eds {
			days[e.path] = e.day
		}
	}
	records, err := rc.recordsFor(g)
	if err != nil {
		return nil, err
	}
	queryTerms := run.terms
	named := run.namedProjects()
	old, err := run.outOfDate()
	if err != nil {
		return nil, err
	}
	score := func(i int) float64 {
		path := g.nodes[i]
		f := 1.0
		// the page the question is about carries its subject in the title: a hub, a person, over a sub-page, a log or a
		// note that only says the words more often
		if len(queryTerms) > 0 {
			f += w.TitleBonus * float64(len(run.covered(run.titleOf[path]))) / float64(len(queryTerms))
		}
		if w.SeedBoost > 0 && run.seeds.has(i) {
			f *= 1 + w.SeedBoost*math.Min(1, run.seeds.w[i])
		}
		if w.SkillBoost > 0 && len(named) == 0 && run.seeds.has(i) && strings.HasPrefix(path, run.s.Areas.Skills+"/") {
			f *= 1 + w.SkillBoost*math.Min(1, run.seeds.w[i])
		}
		switch {
		case old[i]:
			f *= w.ArchiveShare
		case inOne(named, path):
			f *= 1 + w.ProjectBoost
		}
		if _, ok := records[path]; ok {
			f = recordShare
		}
		switch {
		case run.kindOf[path] == KindEpisode:
			e := w.Episode
			if run.window != nil && !(days[path] >= run.window.From && days[path] <= run.window.To) {
				e *= w.OutsideWindow
			}
			if run.groups[path] == "closed" {
				e *= taskClosed
			}
			return r[i] * f * e
		case run.kindOf[path] == KindTask && run.groups[path] == "closed":
			return r[i] * f * taskClosed
		}
		return r[i] * f
	}
	var order []int
	scored := make([]float64, len(g.nodes))
	for i := range g.nodes {
		if r[i] > 0 {
			order = append(order, i)
			scored[i] = score(i)
		}
	}
	sort.SliceStable(order, func(x, y int) bool {
		a, b := order[x], order[y]
		if (a == run.pinned) != (b == run.pinned) {
			return a == run.pinned
		}
		return scored[a] > scored[b]
	})
	order = preferChildren(order, run.lift)
	run.traceRanking(order, r)
	return order, nil
}

// archiveNames are the folders the pages of the past are put away in, in the languages of the areas. A page named like an
// archive is a page about it.
var archiveNames = []string{"archivio", "archive", "archives", "archived", "archivo", "archiv", "arquivo"}

// isArchived is whether a page sits in an archive folder, at any depth: a project keeps its own beside its live pages.
func isArchived(path string) bool {
	segs := strings.Split(path, "/")
	return slices.ContainsFunc(segs[:len(segs)-1], func(s string) bool { return slices.Contains(archiveNames, s) })
}

// outOfDate are the archived pages that give way: those with a live page on the same subject, near them in meaning, that
// the search found too and that holds half the question's words the archived one holds. None when the question looks back.
// What only the archive holds keeps its place: with any live page of the project taken for one on the subject, the answers
// that live only in an archive fell from the first place 11 to 14 times in 20 to 1 to 3.
func (run *recallRun) outOfDate() (map[int]bool, error) {
	if run.old != nil {
		return run.old, nil
	}
	out := map[int]bool{}
	run.old = out
	if run.looksBack() {
		return out, nil
	}
	var live []int
	for _, l := range run.foundOrder {
		if !isArchived(run.g.nodes[l]) {
			live = append(live, l)
		}
	}
	if len(live) == 0 {
		return out, nil
	}
	for i, path := range run.g.nodes {
		if !isArchived(path) {
			continue
		}
		for _, l := range live {
			// the pages are read only for a pair on one subject: an archive may hold thousands
			if !run.sameSubject(i, l) {
				continue
			}
			held, err := run.coverOf(i)
			if err != nil {
				return nil, err
			}
			c, err := run.coverOf(l)
			if err != nil {
				return nil, err
			}
			if 2*c >= held {
				out[i] = true
				break
			}
		}
	}
	return out, nil
}

// sameSubject is whether a live page is about what an archived one is about: it has its file name in the project the
// archive belongs to, or their texts are near.
func (run *recallRun) sameSubject(old, live int) bool {
	return replacesByName(run.g.nodes[old], run.g.nodes[live]) || slices.ContainsFunc(run.g.adj[old], func(e edge) bool {
		return e.to == live && e.meaning && e.w >= run.w.WMeaning*run.w.SameSubject
	})
}

// replacesByName: `x/archivio/2025/note.md` was `x/note.md`, or a page of that name further down in x; not `y/note.md`.
func replacesByName(old, live string) bool {
	segs := strings.Split(old, "/")
	at := slices.IndexFunc(segs, func(s string) bool { return slices.Contains(archiveNames, s) })
	return at > 0 && strings.HasPrefix(live, strings.Join(segs[:at], "/")+"/") && strings.HasSuffix(live, "/"+segs[len(segs)-1])
}

// looksBack is whether the question asks how things were, or for the archive itself.
func (run *recallRun) looksBack() bool {
	return run.isPast || slices.ContainsFunc(wordsOf(run.asked), func(w string) bool { return slices.Contains(archiveNames, w) })
}

// namedProjects are the projects the question names, as folders: a project page with pages of its own, whose title, other
// name or file name the question holds as whole words. One word is enough here, unlike a page's (nameCandidates): only
// the pages the question already reached change place.
func (run *recallRun) namedProjects() []string {
	if run.q == "" || run.w.ProjectBoost == 0 {
		return nil
	}
	says, root := MentionsIn(run.asked), run.s.Areas.Projects+"/"
	seen := map[string]bool{}
	var out []string
	for _, p := range run.g.nodes {
		if !strings.HasPrefix(p, root) || !strings.Contains(p, "/") {
			continue
		}
		dir := p[:strings.LastIndex(p, "/")]
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if _, ok := run.g.index[dir+".md"]; !ok {
			continue
		}
		names := strings.FieldsFunc(run.titleOf[dir+".md"], func(r rune) bool { return strings.ContainsRune("(),:;", r) })
		names = append(names, dir[strings.LastIndex(dir, "/")+1:])
		if slices.ContainsFunc(names, func(n string) bool { return len(contentTerms(n)) > 0 && says(n) }) {
			out = append(out, dir)
		}
	}
	return out
}

// inOne is whether the page is one of the projects or sits in it.
func inOne(projects []string, path string) bool {
	return slices.ContainsFunc(projects, func(p string) bool { return path == p+".md" || strings.HasPrefix(path, p+"/") })
}

// assemble fills the budget: the documents first, then the pages in full, then the related lines.
func (run *recallRun) assemble(order []int) (RecallAnswer, error) {
	used := 0
	for _, d := range run.documents {
		used += d.cost()
	}
	hubs, err := run.collectionHubs()
	if err != nil {
		return RecallAnswer{}, err
	}
	passagesOf := run.passageLookup(hubs)
	pages, shown, used, err := run.fullPages(order, hubs, passagesOf, used)
	if err != nil {
		return RecallAnswer{}, err
	}
	related, used, err := run.relatedPages(order, shown, used)
	if err != nil {
		return RecallAnswer{}, err
	}
	return RecallAnswer{Query: run.q, Pages: pages, Related: related, Documents: run.documents, Tokens: used,
		Meaning: run.meaning, Notes: run.notes}, nil
}

// collectionHubs maps a source page to its collection: it brings what its collection says about the query, passages
// the pack does not carry already.
func (run *recallRun) collectionHubs() (map[string]string, error) {
	hubs := map[string]string{}
	if run.q != "" {
		cols, err := run.opts.Index.Collections(run.ctx)
		if err != nil {
			return nil, err
		}
		for _, c := range cols {
			if c.Hub != "" {
				hubs[c.Hub] = c.ID
			}
		}
	}
	return hubs, nil
}

// passageLookup is the passages of a source page's collection, none the pack carries already and none past docPassages
// of one document.
func (run *recallRun) passageLookup(hubs map[string]string) func(path string) ([]Passage, error) {
	type carriedKey struct {
		doc   string
		chunk int
	}
	carried := map[carriedKey]bool{}
	// …and none past docPassages of one document, those the pack carries already counted
	perDoc := map[string]int{}
	for _, d := range run.documents {
		carried[carriedKey{d.Document, d.Chunk}] = true
		perDoc[d.Document]++
	}
	return func(path string) ([]Passage, error) {
		id, ok := hubs[path]
		if !ok {
			return nil, nil
		}
		found, err := run.opts.Index.Search(run.ctx, run.q, search.Options{
			Limit: passagesMax + len(run.documents), Embedder: run.opts.Embedder, Citations: 2, Forms: run.forms,
			Scope: search.Scope{Kind: search.ScopeCollections, IDs: []string{id}},
		})
		if err != nil {
			return nil, err
		}
		var out []Passage
		for _, r := range found.Results {
			for _, c := range r.Citations {
				p := PassageOf(r, c, passageTokens)
				if p == nil || carried[carriedKey{p.Document, p.Chunk}] || len(out) >= passagesMax || perDoc[p.Document] >= docPassages {
					continue
				}
				perDoc[p.Document]++
				carried[carriedKey{p.Document, p.Chunk}] = true
				out = append(out, *p)
			}
		}
		return out, nil
	}
}

// webWithText is how many pages of the web come with their words while a page written at home waits for a place.
const webWithText = 2

// webLast is the queue with the web's pages past webWithText after all others: a page a chat was told to write says a
// question's words as often as it likes, and four of them left the owner's answer a line with its title. Who has only
// the web's pages gets them as before.
func (run *recallRun) webLast(queue []int, shown map[int]bool) []int {
	n := 0
	for i := range shown {
		if FromTheWeb(run.g.nodes[i]) {
			n++
		}
	}
	var first, last []int
	for _, i := range queue {
		if FromTheWeb(run.g.nodes[i]) && !shown[i] {
			if n++; n > webWithText {
				last = append(last, i)
				continue
			}
		}
		first = append(first, i)
	}
	return append(first, last...)
}

// fullPages are the pages in full: the strongest, while they fit their share; the first always, cut if it must be. It
// returns the tokens used so far, and which pages (by index) are shown.
func (run *recallRun) fullPages(order []int, hubs map[string]string, passagesOf func(string) ([]Passage, error), used int) ([]RecallPage, map[int]bool, int, error) {
	w, g := run.w, run.g
	pages := []RecallPage{}
	shown := map[int]bool{}
	tr := run.opts.Trace
	most := w.FullMax
	if run.q == "" {
		most = coreFull
	}
	for _, i := range order {
		if len(pages) >= most {
			tr.add("full", g.nodes[i], "stopped", "FullMax (%d) pages are in full already", most)
			break
		}
		// a document answers better than the pages: a page the search held under docPageShare of the document's score
		// does not come in full (it can still follow as a line in the related pages); a collection's source page is the
		// document's own page, it stays; so does the best counted page (seed weight 1), or a document leading it by more than
		// 1/docPageShare would leave the pack without a page in full
		if _, isHub := hubs[g.nodes[i]]; run.docLead > 1 && i != run.pinned && !isHub && run.seeds.w[i] < 1 && run.pageScore[g.nodes[i]]/run.docBest < docPageShare {
			tr.add("full", g.nodes[i], "skipped", "a document leads the pack and the search held this page under docPageShare of its score")
			continue
		}
		d, err := run.rc.get(g.nodes[i])
		if err != nil {
			return nil, nil, 0, err
		}
		if d == nil {
			continue
		}
		room := int(math.Floor(float64(run.budget)*w.FullShare)) - used
		body := frontmatter.Text(d.Body)
		// over the share, what held before goes first, unless the question looks back
		if sentTokens(body) > min(room, run.pageRoom()/4) && !run.isPast {
			body, _ = withoutHistory(body)
		}
		size := min(sentTokens(body), run.pageRoom()/4)
		// a page that does not fit ends the pages in full: `order` is relevance, and a smaller page after it (often a task)
		// must not take the place of the one that did not fit. It leads the passages and the related lines, with the rest.
		if len(pages) > 0 && size > room {
			tr.add("full", g.nodes[i], "stopped", "does not fit the budget: %d tokens, %d left of the full share", size, room)
			break
		}
		cutBody, wasCut := excerpt(body, run.cited[g.nodes[i]], run.terms, run.forms, min(run.pageRoom(), max(room, 200)*4))
		passages, err := passagesOf(d.Path)
		if err != nil {
			return nil, nil, 0, err
		}
		facts := FactsOf(d.Body)
		facts.Origin = cutRunes(facts.Origin, maxOriginRecall)
		pages = append(pages, RecallPage{Path: d.Path, Title: d.Title, Kind: d.Kind, By: d.By, Body: cutBody, Cut: wasCut, Passages: passages,
			Origin: facts.Origin, Checked: facts.Checked, Expired: facts.ExpiredOn(run.today)})
		used += sentTokens(cutBody) + pageOverhead
		used += Tokens(facts.Origin) + Tokens(facts.Checked) + Tokens(facts.ExpiredOn(run.today))
		for _, p := range passages {
			used += p.cost()
		}
		shown[i] = true
		if tr != nil {
			tr.add("full", d.Path, "full", "page %d of %d in full, %d tokens", len(pages), w.FullMax, Tokens(cutBody))
		}
	}
	pages, shown, used, err := run.nearPages(order, pages, shown, used)
	if err != nil {
		return nil, nil, 0, err
	}
	used, err = run.roomLeft(pages, used)
	return pages, shown, used, err
}

// roomLeft gives the page that leads, when it is cut, the room the pages after it were allowed and did not take (NearChars): a
// long page alone on its subject was cut at a fifth of what an answer may be, and what it says last was what it lost. Who asks
// for less than the usual budget wants a short answer, and keeps the lines of the related pages instead.
func (run *recallRun) roomLeft(pages []RecallPage, used int) (int, error) {
	if run.q == "" || run.budget < usualBudget || len(pages) == 0 || !pages[0].Cut || pages[0].Near {
		return used, nil
	}
	left := run.w.NearChars
	for _, p := range pages[1:] {
		left -= sentLen(p.Body)
	}
	had := sentLen(pages[0].Body)
	room := min(run.pageRoom()+left, had+(run.budget-linesRoom-used)*4, PageCharsMost)
	if room <= had {
		return used, nil
	}
	d, err := run.rc.get(pages[0].Path)
	if err != nil || d == nil {
		return used, err
	}
	body, history := frontmatter.Text(d.Body), false
	if sentLen(body) > room && !run.isPast {
		body, history = withoutHistory(body)
	}
	was := sentTokens(pages[0].Body)
	pages[0].Body, pages[0].Cut = excerpt(body, run.cited[d.Path], run.terms, run.forms, room)
	pages[0].Cut = pages[0].Cut || history // what held before is on the page and not here
	run.opts.Trace.add("full", d.Path, "full", "%d characters, with the room the other pages left", sentLen(pages[0].Body))
	return used + sentTokens(pages[0].Body) - was, nil
}

// pageRoom is how long a page in full may be as sent: never over what the connector would cut again.
func (run *recallRun) pageRoom() int { return min(cmp.Or(run.w.PageChars, pageChars), pageChars) }

// nearPages adds to the pages in full the next ones, each with what answers in it: all of a short page, of a longer one the
// passage the search found there or, for a page only a link brought (these come last), its opening, marked cut as any page
// that goes on. The right page is often among them, and its title alone does not answer.
func (run *recallRun) nearPages(order []int, pages []RecallPage, shown map[int]bool, used int) ([]RecallPage, map[int]bool, int, error) {
	if run.q == "" {
		return pages, shown, used, nil
	}
	// two orders make the queue, by reciprocal rank: recall's, over the pages the search found, and the search's own
	queue, key := append([]int(nil), order...), map[int]float64{}
	ranked := map[int]bool{}
	for k, i := range order {
		ranked[i] = true
		if _, ok := run.cited[run.g.nodes[i]]; ok {
			key[i] = (1 - run.w.NearSearch) / float64(nearRank+k)
		}
	}
	for k, i := range run.foundOrder {
		if !ranked[i] {
			if !run.strays[i] {
				continue
			}
			queue = append(queue, i)
		}
		key[i] += run.w.NearSearch / float64(nearRank+k)
	}
	// the days a question of time asks about come before both
	for _, i := range run.inWindow {
		key[i]++
	}
	slices.SortStableFunc(queue, func(a, b int) int { return cmp.Compare(key[b], key[a]) })
	near, words := 0, 0
	for _, i := range run.webLast(queue, shown) {
		if near >= run.w.PassageMax {
			break
		}
		if shown[i] {
			continue
		}
		path := run.g.nodes[i]
		d, err := run.rc.get(path)
		if err != nil {
			return nil, nil, 0, err
		}
		if d == nil {
			continue
		}
		body, cut := frontmatter.Text(d.Body), false
		if n := sentLen(body); n > run.w.WholeChars || words+n+(run.w.PassageMax-near-1)*run.w.PassageChars > run.w.NearChars {
			cut, body = true, LedeOf(d.Body)
			if c, ok := run.cited[path]; ok {
				body = underHeading(c, window(c.Text, run.terms, run.forms, run.w.PassageChars))
			}
			body = opening(body, run.pageRoom())
		}
		// where a passage comes from and since when it holds are part of what it says (a chat's day, a page past its date)
		facts := FactsOf(d.Body)
		origin, expired := cutRunes(facts.Origin, maxOriginRecall), facts.ExpiredOn(run.today)
		cost := sentTokens(body) + sentTokens(origin) + sentTokens(facts.Checked) + sentTokens(expired) + pageOverhead
		if used+cost > run.budget-linesRoom {
			run.opts.Trace.add("near", path, "stopped", "the passage costs %d tokens, %d left of the budget", cost, run.budget-linesRoom-used)
			break
		}
		if d.Kind == KindEpisode && !run.anotherEpisode() {
			run.opts.Trace.add("near", path, "skipped", "more diary days than the pack takes")
			continue
		}
		pages = append(pages, RecallPage{Path: d.Path, Title: d.Title, Kind: d.Kind, By: d.By, Body: body, Cut: cut, Near: true,
			Origin: origin, Checked: facts.Checked, Expired: expired})
		run.opts.Trace.add("near", path, "near", "its passage, page %d of %d", near+1, run.w.PassageMax)
		shown[i] = true
		used += cost
		words += sentLen(body)
		near++
	}
	return pages, shown, used, nil
}

// anotherEpisode takes one of the pack's places for diary days past the pages in full, while there are any: a subject is
// named on many days, and they say little of it each. A question about the last days is about the diary, and has more.
func (run *recallRun) anotherEpisode() bool {
	most := run.w.EpisodesMax
	if run.window != nil {
		most = max(most, run.w.RecentEpisodes)
	}
	if run.episodes >= most {
		return false
	}
	run.episodes++
	return true
}

// relatedPages are the one-line pages that follow the ones in full, while they fit what is left of the budget: the
// window's episodes first, then the ranking, at most RelatedMax of them and a few diary days.
func (run *recallRun) relatedPages(order []int, shown map[int]bool, used int) ([]RecallRelated, int, error) {
	w, g := run.w, run.g
	related := []RecallRelated{}
	for _, i := range append(append([]int(nil), run.inWindow...), order...) {
		if len(related) >= w.RelatedMax {
			run.opts.Trace.add("related", g.nodes[i], "stopped", "RelatedMax (%d) lines are listed already", w.RelatedMax)
			break
		}
		if shown[i] {
			continue
		}
		d, err := run.rc.get(g.nodes[i])
		if err != nil {
			return nil, 0, err
		}
		if d == nil {
			continue
		}
		if d.Kind == KindEpisode && !run.anotherEpisode() {
			run.opts.Trace.add("related", d.Path, "skipped", "more diary days than the pack takes")
			continue
		}
		item := RecallRelated{Path: d.Path, Title: d.Title, Kind: d.Kind}
		sent, err := wireTokens(item)
		if err != nil {
			return nil, 0, err
		}
		cost := sent + 5
		if used+cost > run.budget {
			run.opts.Trace.add("related", d.Path, "skipped", "the line costs %d tokens, %d left of the budget", cost, run.budget-used)
			continue
		}
		related = append(related, item)
		run.opts.Trace.add("related", d.Path, "related", "line %d of %d", len(related), w.RelatedMax)
		used += cost
		shown[i] = true
	}
	return related, used, nil
}

// maxOriginRecall is how much of a page's origin recall returns: a source, not a paragraph.
const maxOriginRecall = 200

// cutRunes is s cut to n characters.
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// isSuperseded says whether the page's front matter marks it as replaced.
func isSuperseded(body string) bool {
	switch strings.ToLower(FrontMatter(body)["status"]) {
	case "superseded", "obsolete":
		return true
	}
	return false
}

// sentLen is the length of s as the connector sends it, inside a JSON string: a newline or a quote takes two characters.
func sentLen(s string) int {
	b, _ := json.Marshal(s) // a string always encodes
	return len(b) - 2
}

// sentTokens is what s costs the budget as sent.
func sentTokens(s string) int { return (sentLen(s) + 3) / 4 }

// excerpt is a page's text as the pack shows it within max characters as sent, and whether it is a part of it: whole when
// it fits, else its opening and, after a gap, the best passage the search found past the opening. The passage has a fifth
// of the room: with more, as many answers were lost at the end of a shorter opening as were won.
func excerpt(body string, best search.Citation, terms []string, forms map[string][]string, max int) (string, bool) {
	if sentLen(body) <= max {
		return body, false
	}
	head := opening(body, max)
	text, later := window(best.Text, terms, forms, max/5), false
	if text != "" && !strings.Contains(oneLine(head), oneLine(text)) {
		text = underHeading(best, text)
	} else if text, later = laterLine(head, body[len(head):], terms, forms, max/5), true; text == "" {
		return head, true
	}
	tail := "\n\n" + gap + "\n\n" + text
	// text that is long as sent (marks, a line of code) would leave the page no opening: then the opening alone
	if sentLen(tail) > max/2 {
		return head, true
	}
	short := opening(body, max-sentLen(tail))
	if later && len(coveredForms(head[len(short):], terms, forms)) > 0 {
		return head, true // what would leave the opening may be the answer
	}
	return short + tail, true
}

// laterLine is the line past the opening that says as much of the question as any line of it, the last of those that say the
// most, under its heading, or nothing: a page grows at its end, so what replaced a fact is often past the cut, and the old one shown alone reads
// as the answer. One word in common says too little, unless it is all the question has.
func laterLine(head, rest string, terms []string, forms map[string][]string, room int) string {
	held := func(line string) int {
		if strings.HasPrefix(line, "#") {
			return 0
		}
		return len(coveredForms(line, terms, forms))
	}
	most := min(2, len(terms))
	for line := range strings.SplitSeq(head, "\n") {
		most = max(most, held(line))
	}
	if most == 0 {
		return ""
	}
	// the opening may end inside a line: the rest of it is no line of its own
	_, rest, _ = strings.Cut(rest, "\n")
	// what the line is about is in its heading («Discarded»), which may be above the cut
	heading, under, found := "", "", ""
	for line := range strings.SplitSeq(head, "\n") {
		if strings.HasPrefix(line, "##") {
			heading = line
		}
	}
	for line := range strings.SplitSeq(rest, "\n") {
		if strings.HasPrefix(line, "##") {
			heading = line
		}
		if n := held(line); n >= most {
			found, under, most = line, heading, n
		}
	}
	text := window(found, terms, forms, room)
	if text == "" || under == "" {
		return text
	}
	return cutRunes(under, headingChars) + "\n\n" + text
}

// opening is the start of a page within max characters as sent: whole lines and, when the next one is long enough to
// leave over a quarter of the room empty, the start of that one.
func opening(body string, max int) string {
	end, left := 0, max
	for end < len(body) {
		line, _, more := strings.Cut(body[end:], "\n")
		n := sentLen(line)
		if n > left {
			break
		}
		end += len(line)
		if more {
			end++
			n += 2
		}
		left -= n
	}
	head := body[:end]
	if end < len(body) && left > max/4 {
		line, _, _ := strings.Cut(body[end:], "\n")
		head += lineStart(line, left)
	}
	return strings.TrimRightFunc(head, unicode.IsSpace)
}

// lineStart is the start of a line within max characters as sent, cut at a word when there is one in its second half.
func lineStart(line string, max int) string {
	whole := line
	for line != "" && sentLen(line) > max {
		line = prefixUnits(line, utf16Len(line)*9/10)
	}
	if at := strings.LastIndex(line, " "); len(line) < len(whole) && at > len(line)/2 {
		line = line[:at]
	}
	return line
}

// underHeading is a passage's text under the heading it sits under on its page, unless it opens with it.
func underHeading(c search.Citation, text string) string {
	if c.Heading == "" || strings.HasPrefix(text, "#") {
		return text
	}
	return "## " + cutRunes(c.Heading, headingChars) + "\n\n" + text
}

// partEnd is where a passage may be cut: after a line, or after the end of a sentence.
var partEnd = regexp.MustCompile(`\n+|[.!?;]["')\]*_]*\s+`)

// window is the part of a passage, at most max characters, that holds most of the question's words: whole lines and
// sentences, the first such part when several hold as many (so a passage only the meaning found opens at its start).
func window(text string, terms []string, forms map[string][]string, max int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	var parts []string
	at := 0
	for _, m := range partEnd.FindAllStringIndex(text, -1) {
		parts = append(parts, text[at:m[1]])
		at = m[1]
	}
	parts = append(parts, text[at:])
	lens, says := make([]int, len(parts)), make([]map[string]bool, len(parts))
	for i, p := range parts {
		lens[i], says[i] = utf8.RuneCountInString(p), coveredForms(p, terms, forms)
	}
	from, to, bestHeld := 0, 0, -1
	for i := range parts {
		n, end, held := 0, i, map[string]bool{}
		for ; end < len(parts) && n+lens[end] <= max; end++ {
			n += lens[end]
			maps.Copy(held, says[end])
		}
		if end == i { // one sentence longer than the room: it is cut below
			end++
			maps.Copy(held, says[i])
		}
		if len(held) > bestHeld {
			from, to, bestHeld = i, end, len(held)
		}
	}
	best := strings.TrimSpace(strings.Join(parts[from:to], ""))
	if utf8.RuneCountInString(best) > max {
		best = cutPassage(best, max/4)
	}
	return best
}

// cutTo is a body cut at a line so it fits max tokens, and whether it was. Lines, not paragraphs: a page's sections
// are long lists, and a cut at the first paragraph that does not fit would leave most of the room unused.
func cutTo(body string, max int) (string, bool) {
	if Tokens(body) <= max {
		return body, false
	}
	out := ""
	for _, l := range strings.Split(body, "\n") {
		next := l
		if out != "" {
			next = out + "\n" + l
		}
		if Tokens(next) > max {
			break
		}
		out = next
	}
	if out == "" {
		out = prefixUnits(body, max*4)
	}
	return strings.TrimRightFunc(out, unicode.IsSpace), true
}

var errNoIndex = errors.New("recall: a query needs the search index")
