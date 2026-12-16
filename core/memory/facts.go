package memory

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"kedalio/core/frontmatter"
)

// The front matter keys a page may use to say how far it can be trusted. All are optional: a page without them is as valid
// as before.
const (
	// KeyOrigin is where the page comes from, on one line: an https address, a [[page]] or a few words.
	KeyOrigin = "origin"
	// KeyChecked is the day the page was last checked against its source, YYYY-MM-DD.
	KeyChecked = "checked"
	// KeyUntil is the last day the page holds, YYYY-MM-DD: from the day after, it weighs less in recall.
	KeyUntil = "until"
)

// FactDayKeys are the keys that hold a day.
var FactDayKeys = []string{KeyChecked, KeyUntil}

// PageFacts is what a page says of its own standing. A malformed day is left out: reading never fails on it.
type PageFacts struct {
	Origin  string
	Checked string // YYYY-MM-DD, "" when absent or malformed
	Until   string // YYYY-MM-DD, "" when absent or malformed
}

// IsZero says the page states none of the three.
func (f PageFacts) IsZero() bool { return f == PageFacts{} }

// ExpiredOn is the page's until when it is before today (YYYY-MM-DD); "" when the page still holds or has no until.
func (f PageFacts) ExpiredOn(today string) string {
	if f.Until != "" && f.Until < today {
		return f.Until
	}
	return ""
}

// ValidDay says s is a day that exists, written YYYY-MM-DD.
func ValidDay(s string) bool {
	t, err := time.Parse(dayLayout, s)
	return err == nil && t.Format(dayLayout) == s
}

// FactsOf reads the page's origin, checked and until from its front matter.
func FactsOf(body string) PageFacts {
	fm := frontmatter.Fields(body)
	f := PageFacts{Origin: strings.TrimSpace(fm[KeyOrigin])}
	if v := fm[KeyChecked]; ValidDay(v) {
		f.Checked = v
	}
	if v := fm[KeyUntil]; ValidDay(v) {
		f.Until = v
	}
	return f
}

// BadFactDays are the day keys a write brings or changes to something that is not a real day: a key whose value in next is
// not one and is not what was already there, so a page that holds a malformed value stays editable. It returns the keys
// with their values.
func BadFactDays(was, next string) map[string]string {
	old, now := frontmatter.Fields(was), frontmatter.Fields(next)
	out := map[string]string{}
	for _, k := range FactDayKeys {
		v, in := now[k]
		if !in || ValidDay(v) {
			continue
		}
		if o, had := old[k]; had && o == v {
			continue
		}
		out[k] = v
	}
	return out
}

// inferredRe finds the «(inferred)» mark of any shipped language (Language.Inferred). It is built on first use: the
// languages register in init, from files of their own.
var (
	inferredRe   *regexp.Regexp
	inferredOnce sync.Once
)

// WithoutInferred is s without its «(inferred)» marks, in any shipped language: the mark says how a line is known, not
// what it states.
func WithoutInferred(s string) string {
	inferredOnce.Do(func() {
		var words []string
		for _, l := range Languages() {
			words = append(words, regexp.QuoteMeta(l.Inferred))
		}
		inferredRe = regexp.MustCompile(`\s*\((?i:` + strings.Join(words, "|") + `)\)`)
	})
	return inferredRe.ReplaceAllString(s, "")
}
