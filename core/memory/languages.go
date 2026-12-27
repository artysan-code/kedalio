package memory

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// A Language is everything the core says or names in a database's language, in one place: a language is a file
// (lang_<code>.go) that calls register, and nothing else changes when one is added. The language is fixed when the
// database is created (it picks where its pages live), so none of this may change for a language already shipped.
// Placeholders are {weekday} {day} {month} {year} {date} {n}.
type Language struct {
	Code string // ISO 639-1, lowercase: «it»
	Name string // English name, what memory_meta stores: «Italian»

	Areas Areas  // lowercase ASCII folder names
	Weeks string // the folder of week summaries, under the diary's

	AboutMe string // the title of the owner's own page, made by the first fact about them

	NotesHead string // the heading the upkeep files a fact under, without the «## »
	FromInbox string // «from inbox» in «(from inbox, 2026-12-03)»

	Days      [7]string  // from Sunday
	Months    [12]string // from January
	DateFmt   string     // a day as a diary's lede says it, from {weekday} {day} {month} {year}
	DiaryLede string     // the line under a day's title, with {date}
	InboxLede string     // the line under the inbox's title

	Done, Dropped     string // a lone closure's ending: «[[t-x]] Title: done»
	DonePl, DroppedPl string // the counts of a grouped one: «2 done, 1 dropped»
	Closed            string // a grouped closure's head, with {n}: «closed {n} tasks: »

	Inferred string // the word of a line's «(inferred)» mark: what the owner did not say, the assistant concluded

	// Common are the words that say nothing of a question's subject: articles, prepositions, pronouns, the verbs «be» and
	// «have». Without accents, «ß» as «ss».
	Common string
}

var languages = map[string]*Language{}

func register(l *Language) { languages[l.Code] = l }

// Languages are the shipped languages, by code.
func Languages() []*Language {
	out := make([]*Language, 0, len(languages))
	for _, l := range languages {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// LanguageList is the accepted values, for an error or a help text: «English (en), Italian (it)…».
func LanguageList() string {
	var parts []string
	for _, l := range Languages() {
		parts = append(parts, l.Name+" ("+l.Code+")")
	}
	return strings.Join(parts, ", ")
}

// FindLanguage reads a language setting: a code («it»), a name («Italian») or a locale («it_IT.UTF-8», «es-ES»), in
// any case. «ital…» has always meant Italian. False when it is none of the shipped ones.
func FindLanguage(s string) (*Language, bool) {
	l := strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(l, "_-.:@"); i > 0 {
		l = l[:i]
	}
	if l == "" {
		return nil, false
	}
	for _, g := range languages {
		if l == g.Code || l == strings.ToLower(g.Name) {
			return g, true
		}
	}
	if strings.HasPrefix(l, "ital") {
		return languages["it"], true
	}
	return nil, false
}

// LanguageNamed is the language a database stores by name; English for one it does not know (the code before 1.5
// wrote only English and Italian, and read every other name as English).
func LanguageNamed(name string) *Language {
	if l, ok := FindLanguage(name); ok {
		return l
	}
	return languages["en"]
}

// LanguageOf is the language whose area names these are; English for names that are none's (a store set by hand).
func LanguageOf(a Areas) *Language {
	for _, l := range languages {
		if l.Areas == a {
			return l
		}
	}
	return languages["en"]
}

// LongDate is a day as the diary's lede says it: «martedì 3 novembre 2026», «Tuesday 3 November 2026».
func (l *Language) LongDate(t time.Time) string {
	return strings.NewReplacer(
		"{weekday}", l.Days[t.Weekday()],
		"{day}", strconv.Itoa(t.Day()),
		"{month}", l.Months[t.Month()-1],
		"{year}", strconv.Itoa(t.Year()),
	).Replace(l.DateFmt)
}
