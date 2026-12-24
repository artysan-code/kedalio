package mcp

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
)

var (
	itLang = memory.LanguageNamed("Italian")
	enLang = memory.LanguageNamed("English")
)

// What is written in a language reads back in it: a grouped closure, then one more task closed, in every language.
func TestClosuresRoundTripInEveryLanguage(t *testing.T) {
	titles := func(id string) string { return "Title of " + id }
	for _, l := range memory.Languages() {
		body := dayHead
		body = addClosure(body, "10:00", closing("t-a", true), l, titles)
		body = addClosure(body, "10:05", closing("t-b", false), l, titles)
		body = addClosure(body, "10:06", closing("t-c", true), l, titles)
		want := "- 10:00–10:06 " + strings.Replace(l.Closed, "{n}", "3", 1) + "2 " + l.DonePl + ", 1 " + l.DroppedPl +
			" — [[t-a|Title of t-a]], [[t-b|Title of t-b]], [[t-c|Title of t-c]]\n"
		if !strings.HasSuffix(body, want) {
			t.Errorf("%s: %q does not end with %q", l.Code, body, want)
		}
		if lone := addClosure(dayHead, "10:00", closing("t-a", false), l, titles); !strings.HasSuffix(lone, "[[t-a]] Title of t-a: "+l.Dropped+"\n") {
			t.Errorf("%s: lone closure %q", l.Code, lone)
		}
	}
}

// Version 1.4.0 read a grouped line of one task as well as of many («closed 1 task: …», a line a person may write).
func TestGroupedClosureOfOneTaskIsReadInSingularAndPlural(t *testing.T) {
	titles := func(id string) string { return "Title of " + id }
	for _, c := range []struct {
		line string
		l    *memory.Language
	}{
		{"closed 1 task: 1 done — [[t-a|Title of t-a]]", enLang},
		{"chiuse 1 task: 1 completate — [[t-a|Title of t-a]]", itLang},
	} {
		if done, dropped, links, ok := closureOf(c.line, titles); !ok || done != 1 || dropped != 0 || len(links) != 1 {
			t.Errorf("%q: %d %d %v %v", c.line, done, dropped, links, ok)
		}
	}
	// the singular of the head is its plural without the last letter of each word after the number
	for _, l := range memory.Languages() {
		if !closedHeadFits(l, strings.Replace(l.Closed, "{n}", "2", 1)) {
			t.Errorf("%s: the plural head %q is not read", l.Code, l.Closed)
		}
	}
	for _, c := range []struct{ code, head string }{
		{"es", "1 tarea cerrada: "}, {"fr", "1 tâche clôturée : "}, {"pt", "1 tarefa fechada: "}, {"de", "1 Aufgabe abgeschlossen: "},
	} {
		l := memory.LanguageNamed(c.code)
		if !closedHeadFits(l, c.head) {
			t.Errorf("%s: %q is not read", c.code, c.head)
		}
	}
}

func closedHeadFits(l *memory.Language, head string) bool {
	return closedCount(head) > 0 && regexp.MustCompile(`^`+closedHead(l, `\d+`)).MatchString(head)
}

// The grouped head says the number first, as a Spanish, French or Portuguese sentence does.
func TestClosedHeadsAreWrittenInTheLanguage(t *testing.T) {
	for code, want := range map[string]string{
		"es": "{n} tareas cerradas: ", "fr": "{n} tâches clôturées : ", "pt": "{n} tarefas fechadas: ",
	} {
		if got := memory.LanguageNamed(code).Closed; got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
	if got := memory.LanguageNamed("de").FromInbox; got != "aus der Inbox" {
		t.Errorf("de FromInbox: %q", got)
	}
}

func TestWeeksAndNotesPatternsKnowEveryLanguage(t *testing.T) {
	for _, l := range memory.Languages() {
		if !weekRest.MatchString(l.Weeks + "/2026-w42") {
			t.Errorf("%s: the week folder %q is not a diary week", l.Code, l.Weeks)
		}
		if !notesHead.MatchString("## " + l.NotesHead) {
			t.Errorf("%s: the notes heading %q is not found", l.Code, l.NotesHead)
		}
	}
}

// A database made in each language: its area names, a page in them, a line in the diary and one in the inbox, the
// session's answer and the instructions.
func TestDatabaseInEveryLanguage(t *testing.T) {
	for _, l := range memory.Languages() {
		t.Run(l.Code, func(t *testing.T) {
			r := newLangRig(t, l.Name)
			s := r.session(t)
			if !strings.Contains(r.srv.instructions(), "Answer in "+l.Name+".") {
				t.Errorf("instructions: %q", r.srv.instructions())
			}
			if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"}); st["folder"] == nil {
				t.Errorf("session_start: %v", st)
			}
			page := l.Areas.People + "/alice-rossi.md"
			mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": page,
				"body": "# Alice Rossi\n\nAlice Rossi is a friend who grows tomatoes on her balcony every summer.\n"})
			if d, err := r.store.Get(ctx, page); err != nil || d == nil {
				t.Fatalf("%s: %v %v", page, d, err)
			}
			day := mustCall(t, s, "memory_write", map[string]any{"op": "append", "text": "Watered the tomatoes"})
			dd, err := r.store.Get(ctx, day["added"].(string))
			if err != nil || dd == nil || !strings.HasPrefix(dd.Path, l.Areas.Diary+"/") ||
				!strings.Contains(dd.Body, strings.Replace(l.DiaryLede, "{date}", l.LongDate(time.Now().In(time.UTC)), 1)) {
				t.Fatalf("diary: %v %v", dd, err)
			}
			mustCall(t, s, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "Alice Rossi likes basil"})
			in, err := r.store.Get(ctx, l.Areas.Inbox+"/inbox.md")
			if err != nil || in == nil || !strings.Contains(in.Body, l.InboxLede) {
				t.Fatalf("inbox: %v %v", in, err)
			}
			// a fact about a page goes under its notes heading, in the language
			mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Alice Rossi also grows basil", "about": page})
			if d, _ := r.store.Get(ctx, page); d == nil || !strings.Contains(d.Body, "## "+l.NotesHead+"\n") {
				t.Errorf("remember: %v", d)
			}
			if r.srv.lang() != l {
				t.Errorf("lang() = %s", r.srv.lang().Code)
			}
		})
	}
}
