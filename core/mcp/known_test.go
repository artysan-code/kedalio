package mcp

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"kedalio/core/tasks"
)

// a preference the owner stated once is on their page; a request that sounds complete («suggest some names») gives an
// assistant no reason to look for it, so the session start has to bring it
func TestSessionStartBringsTheOwnersPageAndTheProjects(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	out := mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/tern-shop"})
	if out["owner"] != nil || out["facts"] != nil {
		t.Fatalf("an empty memory has nothing to bring: %v", out)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "me", "text": "Never more than three options at a time."})
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "tern-shop", "text": "The deploy must exclude uploads/."})
	has := func(out map[string]any, key, words string) bool {
		m, _ := out[key].(map[string]any)
		return m != nil && strings.Contains(fmt.Sprint(m["text"]), words) && m["note"] != ""
	}
	// no project has this folder yet: the page of its name is still the one that matters
	out = mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/tern-shop"})
	if !has(out, "owner", "three options") || !has(out, "facts", "uploads/") {
		t.Errorf("the owner's page and the folder's: %v", out)
	}
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/tern-shop", "name": "work/tern-shop"})
	out = mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/tern-shop"})
	if out["project"] != "work/tern-shop" || !has(out, "facts", "uploads/") {
		t.Errorf("the project's page: %v", out)
	}
	// elsewhere only what is the owner's
	out = mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/heron-shop"})
	if !has(out, "owner", "three options") || out["facts"] != nil {
		t.Errorf("another folder: %v", out)
	}
}

// after a year the owner's page is long: the preferences on it must not be cut off by the facts around them
func TestSessionStartKeepsWhatALongPageAsksFor(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	page := "# About me\n\nAlice, who makes web shops.\n\n## Notes\n\n- Never more than three options at a time. (2026-01-02)\n"
	for i := range 45 {
		page += fmt.Sprintf("- In week %d she went swimming with a friend and came home late. (2026-02-03)\n", i)
	}
	page += "- In mails to clients, no exclamation marks: always end with A. Merel. (2026-11-05)\n"
	if w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/about-me.md", "base_rev": 0, "body": page}); w["written"] == nil {
		t.Fatalf("the page was not written: %v", w)
	}
	out := mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/heron-shop"})
	text := fmt.Sprint(out["owner"].(map[string]any)["text"])
	if !strings.Contains(text, "three options") || !strings.Contains(text, "A. Merel") || !strings.Contains(text, "web shops") {
		t.Errorf("a preference was cut off: %s", text)
	}
	if strings.Contains(text, "swimming") || len(strings.Fields(text)) > knownWords+10 {
		t.Errorf("what asks for nothing is left on the page: %s", text)
	}
}

// `remember` adds at the end: cut from its start, a long project page kept the fact that had been replaced and dropped the
// one that replaced it; cut from its end, it lost the old ones that still hold
func TestSessionStartBringsALongProjectPageWhole(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	page := "# Tern-shop\n\nThe shop of a client.\n\n## Notes\n\n- The site is released on Wednesday mornings. (2026-01-02)\n" +
		"- Parcels go out with the courier Merel. (2026-01-03)\n"
	for i := range 40 {
		page += fmt.Sprintf("- In round %d of the tests the menu opened twice on small phones and was mended. (2026-02-03)\n", i)
	}
	page += "- The site is now released on Friday afternoons. (2026-11-05)\n"
	if w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/tern-shop.md", "base_rev": 0, "body": page}); w["written"] == nil {
		t.Fatalf("the page was not written: %v", w)
	}
	out := mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/tern-shop"})
	if text := fmt.Sprint(out["facts"].(map[string]any)["text"]); text != strings.TrimSpace(page) {
		t.Errorf("not the whole page: %s", text)
	}
}

// a page from before the rules, or a start that would not fit before the first word: the new lines whole, and of the old
// ones enough to know that the page has them
func TestAPageTooLongKeepsItsNewLinesAndTheStartOfTheOld(t *testing.T) {
	page := "# Shop\n\nThe shop of a client.\n\n## Shipping\n\n- Parcels go out with the courier Merel, before noon. (2026-01-03)\n"
	for i := range 70 {
		page += fmt.Sprintf("- In round %d of the tests the menu opened twice on small phones and was mended. (2026-02-03)\n", i)
	}
	page += "\n## Later\n\n- The site is now released on Friday afternoons. (2026-11-05)\n"
	text := wholePage(page, knownWords)
	for _, want := range []string{"The shop of a client.", "released on Friday afternoons. (2026-11-05)", "- Parcels go out", "read the page"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing: %s", want, text)
		}
	}
	if n := len(strings.Fields(text)); n > knownWords*3/2+40 {
		t.Errorf("%d words", n)
	}
}

// Claude Code drops what a hook says over 10,000 characters: a page of long words must not push out the open tasks
func TestTheTextOfASessionStartFitsBeforeTheFirstWord(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	page := "# Tern-shop\n\nThe shop of a client.\n\n- Parcels go out with the courier Merel. (2026-01-03)\n"
	for i := range 85 {
		page += fmt.Sprintf("- %d internationalisation responsibilities notwithstanding misunderstandings characteristically. (2026-02-03)\n", i)
	}
	page += "- The site is now released on Friday afternoons. (2026-11-05)\n"
	if w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/tern-shop.md", "base_rev": 0, "body": page}); w["written"] == nil {
		t.Fatalf("the page was not written: %v", w)
	}
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/tern-shop", "name": "work/tern-shop"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Mend the menu", "project": "work/tern-shop"})
	text, err := r.srv.SessionText(ctx, "/home/alice/work/tern-shop")
	if err != nil || utf8.RuneCountInString(text) > maxSessionText {
		t.Fatalf("%v, %d characters", err, utf8.RuneCountInString(text))
	}
	for _, want := range []string{"Friday afternoons", "- Parcels", "Mend the menu"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing: %s", want, text)
		}
	}
}

// a page of prose has no lines to choose from: its start, and the word that it goes on
func TestALongPageOfProseSaysThatItIsCut(t *testing.T) {
	text := newestWhole("# Shop\n\n"+strings.Repeat("word ", 400), 300)
	if !strings.Contains(text, "read the page") || len(strings.Fields(text)) > 330 {
		t.Errorf("%s", text)
	}
	if short := "# Shop\n\n- One line."; newestWhole(short, 300) != short {
		t.Error("a short page comes as it is")
	}
}

// two people on one account: the owner's page would pass for that of whoever is speaking
func TestSessionStartKeepsTheOwnersPageBackWithPeopleOn(t *testing.T) {
	r, st := peopleRig(t, "English")
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "me", "text": "Never more than three options at a time."})
	if out := mustCall(t, s, "session_start", map[string]any{}); out["owner"] == nil {
		t.Fatalf("with people off the page comes: %v", out)
	}
	if err := st.SetOn(ctx, "people", true); err != nil {
		t.Fatal(err)
	}
	if out := mustCall(t, r.session(t), "session_start", map[string]any{}); out["owner"] != nil {
		t.Errorf("the owner's page was handed to someone who may be another: %v", out["owner"])
	}
}

// The hook says that session_start is done: what it leaves out nobody asks for again.
func TestTheSessionsTextHasAllThatSessionStartTells(t *testing.T) {
	r, st := peopleRig(t, "English")
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/what-not-to-keep.md", "body": "---\nblock: [falcon]\n---\n\n# What not to keep\n\nNothing about anybody's health.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "ask about the visa"})
	if _, err := r.srv.cfg.Tasks.Add(ctx, tasks.Input{Title: "Return the books", Labels: &[]string{tasks.ToConfirm}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOn(ctx, "people", true); err != nil {
		t.Fatal(err)
	}
	text, err := r.srv.SessionText(ctx, "/home/alice/work/new-site")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Who uses this account", "anybody's health", "falcon", "wait for their yes: 1", "inbox, still to be sorted: 1", "of no project yet"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Return the books") {
		t.Error("a task nobody confirmed stands among the owner's words")
	}
}
