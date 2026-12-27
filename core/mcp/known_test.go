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
	owners := func() string {
		out := mustCall(t, s, "session_start", map[string]any{"dir": "/home/alice/work/heron-shop"})
		return fmt.Sprint(out["owner"].(map[string]any)["text"])
	}
	if text := owners(); !strings.Contains(text, "swimming") {
		t.Errorf("a page within the limit did not come whole: %s", text)
	}
	// a page longer than the rules let one be
	seedPage(t, r, "me/about-me.md", page+strings.Repeat("- In another week she went swimming again and came home early. (2026-11-06)\n", 30))
	text := owners()
	if !strings.Contains(text, "three options") || !strings.Contains(text, "A. Merel") || !strings.Contains(text, "web shops") {
		t.Errorf("a preference was cut off: %s", text)
	}
	if strings.Contains(text, "swimming") || len(strings.Fields(text)) > hardWords*11/10+10 {
		t.Errorf("what asks for nothing is left on the page: %s", text)
	}
}

// Claude Code shows the start alone of a hook that says more than 10,000 characters: a page of long words must not push out the open tasks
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
	for _, want := range []string{"- Parcels", "lines are missing here", "Friday afternoons", "Mend the menu"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing: %s", want, text)
		}
	}
}

// a small memory is listed one line a page, and forty long lines are more than a hook may say
func TestTheListOfPagesGivesWayWhenItDoesNotFit(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	owner := "# About me\n\nAlice, who keeps a shop.\n\n" + strings.Repeat("- Never a telephone conversation before breakfast, whatever happens. (2026-02-03)\n", 26)
	if w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/about-me.md", "base_rev": 0, "body": owner}); w["written"] == nil {
		t.Fatalf("the page was not written: %v", w)
	}
	for i := range maxPagesListed {
		body := fmt.Sprintf("# Subject %d-%s\n\n%s.\n", i, strings.Repeat(string(rune('a'+i%26)), 9), strings.TrimSpace(strings.Repeat(fmt.Sprintf("Sentence%d about it ", i), 16)))
		if w := mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": fmt.Sprintf("notes/subject-%d-%s.md", i, strings.Repeat("of-a-long-name-", 5)), "base_rev": 0, "body": body, "distinct": true}); w["written"] == nil {
			t.Fatalf("the page was not written: %v", w)
		}
	}
	text, err := r.srv.SessionText(ctx, "/home/alice/desk")
	if err != nil || utf8.RuneCountInString(text) > maxSessionText || !strings.Contains(text, "40 other pages") {
		t.Errorf("%v, %d characters: %s", err, utf8.RuneCountInString(text), text)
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
