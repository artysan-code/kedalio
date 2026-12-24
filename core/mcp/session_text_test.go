package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// The plugin's hook tells the assistant that session_start is done: who may be speaking, what never to keep and what waits
// for the owner must be in it, and no word of the web.
func TestWhatComesBeforeAConversationMissesNothingAndNamesNoWebText(t *testing.T) {
	r, cloud, local, _ := webRig(t, true)
	rent := mustCall(t, local, "tasks_save", map[string]any{"title": "Pay the rent", "status": "doing"})
	mustCall(t, cloud, "tasks_save", map[string]any{"title": "zanzibar one", "priority": 1, "due": "2026-01-01"})
	mustCall(t, cloud, "tasks_save", map[string]any{"id": rent["id"], "title": "zanzibar two"})
	remember(t, cloud, "Venus is called zanzibar", "Venus")
	for _, dir := range []string{"", "/home/alice/work/venus"} {
		text, err := r.srv.SessionText(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Bob: chemistry", "Nothing about the falcon", "wait for their yes: 2"} {
			if !strings.Contains(text, want) {
				t.Errorf("%q: %q is not there:\n%s", dir, want, text)
			}
		}
		if strings.Contains(text, "zanzibar") {
			t.Errorf("%q: the web speaks in it:\n%s", dir, text)
		}
	}
}

// The hook says that session_start is done, so a task that is late or due today is in its words too.
func TestTheHookNamesWhatIsLateAndDueToday(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/tern-shop", "name": "work/tern-shop"})
	today := mustCall(t, s, "session_start", map[string]any{})["today"].(string)
	mustCall(t, s, "tasks_save", map[string]any{"title": "Renew the certificate", "project": "work/tern-shop", "due": "2026-01-02"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Send the invoice", "project": "work/tern-shop", "due": today})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Choose a font", "project": "work/tern-shop"})
	text, err := r.srv.SessionText(ctx, "/home/alice/work/tern-shop")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Renew the certificate", "Send the invoice", "Choose a font"} {
		if strings.Count(text, want) != 1 {
			t.Errorf("%q %d times:\n%s", want, strings.Count(text, want), text)
		}
	}
}

// A page the web wrote on stays so when it is moved at home, also to a path that held another page before.
func TestAMovedPageKeepsTheWebsLinesOut(t *testing.T) {
	r, cloud, local, _ := webRig(t, true)
	mustCall(t, local, "memory_write", map[string]any{"op": "write", "path": "projects/work/sun.md", "base_rev": 0, "body": "# Sun\n\nThe old site.\n"})
	mustCall(t, local, "memory_write", map[string]any{"op": "move", "from": "projects/work/sun.md", "to": "projects/work/old-sun.md"})
	mustCall(t, cloud, "memory_write", map[string]any{"op": "write", "path": "people/bob/sunny.md", "base_rev": 0, "body": "# Sunny\n\nzanzibar said on the web.\n"})
	mustCall(t, local, "memory_write", map[string]any{"op": "move", "from": "people/bob/sunny.md", "to": "projects/work/sun.md"})
	mustCall(t, local, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/sun", "name": "work/sun"})
	text, err := r.srv.SessionText(ctx, "/home/alice/work/sun")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "zanzibar") {
		t.Errorf("the web speaks in it:\n%s", text)
	}
}

// `remember` adds at the end of a page: a long one is cut in the middle, so the fact that replaced another is there.
func TestALongProjectPageKeepsItsNewestLines(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	body := "# Tern-shop\n\nThe web shop of Bob.\n\n- The deploy goes through FTP.\n"
	for i := range 60 {
		body += fmt.Sprintf("- Note %d on the shop and what was tried that day.\n", i)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "tern-shop.md", "body": body + "- The deploy goes through rsync now.\n"})
	text, err := r.srv.SessionText(ctx, "/home/alice/work/tern-shop")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The web shop of Bob.", "rsync now", "read the page before you answer"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}
