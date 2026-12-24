package mcp

import (
	"regexp"
	"strconv"
	"strings"

	"kedalio/core/memory"
)

// lang is the language of this installation's pages, found from its area names (fixed when the database is made).
func (s *Server) lang() *memory.Language { return memory.LanguageOf(s.areas) }

// What the core wrote in a page it reads back is matched in every shipped language, not only the installation's: a
// page moved or imported from another one still folds and files the same way. The patterns come from the table.
var (
	notesHead = regexp.MustCompile(`(?i)^##\s+(` + anyOf(func(l *memory.Language) string { return l.NotesHead }) + `|note)\s*$`)
	weekRest  = regexp.MustCompile(`(?i)^(settimane|` + anyOf(func(l *memory.Language) string { return l.Weeks }) +
		`)/\d{4}-w(0[1-9]|[1-4]\d|5[0-3])$`)
	// closeSingle is a lone closure's text: `[[t-…]] Title: done`.
	closeSingle = regexp.MustCompile(`^\[\[(t-[^\]|]+)\]\] (.*): (` +
		anyOf(func(l *memory.Language) string { return l.Done }, func(l *memory.Language) string { return l.Dropped }) + `)$`)
	// closeGroup is a grouped one: `closed 63 tasks: 41 done, 22 dropped — [[t-a|Title]], [[t-b]]`.
	closeGroup = regexp.MustCompile(`^(?:` + closedHeads(`\d+`) + `)(.*) — (\[\[t-[^\]]+\]\](?:, \[\[t-[^\]]+\]\])*)$`)
	closeDone  = regexp.MustCompile(`(\d+) (?:` + anyOf(func(l *memory.Language) string { return l.DonePl }) + `)`)
	closeDrop  = regexp.MustCompile(`(\d+) (?:` + anyOf(func(l *memory.Language) string { return l.DroppedPl }) + `)`)
	// closeCounts read the number of a grouped line's head, one pattern for each language (its head has {n} anywhere)
	closeCounts = func() []*regexp.Regexp {
		var out []*regexp.Regexp
		for _, l := range memory.Languages() {
			out = append(out, regexp.MustCompile(`^`+closedHead(l, `(\d+)`)))
		}
		return out
	}()
	closeLink = regexp.MustCompile(`\[\[t-[^\]]+\]\]`)
)

// anyOf is the alternation, quoted, of what each shipped language says; more than one field may be given.
func anyOf(fields ...func(*memory.Language) string) string {
	var alts []string
	seen := map[string]bool{}
	for _, l := range memory.Languages() {
		for _, f := range fields {
			if f == nil {
				continue
			}
			if w := f(l); !seen[w] {
				seen[w] = true
				alts = append(alts, regexp.QuoteMeta(w))
			}
		}
	}
	return strings.Join(alts, "|")
}

// closedHeads is the alternation of every language's head.
func closedHeads(n string) string {
	var alts []string
	for _, l := range memory.Languages() {
		alts = append(alts, closedHead(l, n))
	}
	return strings.Join(alts, "|")
}

// pluralEnd is the last letter, s or n, of a word of the head after the number: «tasks», «tareas», «Aufgaben».
var pluralEnd = regexp.MustCompile(`([sn])([ :]|$)`)

// closedHead is a language's grouped closure head as a pattern, its {n} replaced by n. The words after the number may
// lose their plural ending, as the code before 1.5 read «closed 1 task:» as well as «closed 2 tasks:».
func closedHead(l *memory.Language, n string) string {
	pre, post, _ := strings.Cut(l.Closed, "{n}")
	return regexp.QuoteMeta(pre) + n + pluralEnd.ReplaceAllString(regexp.QuoteMeta(post), "${1}?${2}")
}

// closedCount is the number of tasks a grouped line's text says it closed (0 when none of the languages' heads fits).
func closedCount(text string) int {
	for _, re := range closeCounts {
		if m := re.FindStringSubmatch(text); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	return 0
}

// isDone says whether a lone closure's ending is one language's «done».
func isDone(word string) bool {
	for _, l := range memory.Languages() {
		if word == l.Done {
			return true
		}
	}
	return false
}
