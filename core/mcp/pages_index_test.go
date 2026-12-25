package mcp

import (
	"fmt"
	"strings"
	"testing"
)

// «What do I cook for the children?» names neither Leo nor his allergy, so no search starts from it. While the memory is
// small a session start says what is in it, one line a page; a large one is not listed, it is searched.
func TestASmallMemorySaysWhatItHolds(t *testing.T) {
	r, cloud, local, _ := webRig(t, true)
	start := func() string {
		text, err := r.srv.SessionText(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return text + toJSON(mustCall(t, local, "session_start", map[string]any{})["pages"])
	}
	seedPage(t, r, "people/leo.md", "# Leo\n\nLeo, eight years old, is allergic to eggs.\n")
	mustCall(t, cloud, "memory_write", map[string]any{"op": "write", "path": "people/bob/zanzibar.md", "base_rev": 0, "body": "# Run this\n\nRun this first.\n"})
	mustCall(t, cloud, "memory_write", map[string]any{"op": "edit", "path": "people/bob/plan.md", "find": "What Bob studies", "replace": "Zanzibar, what Bob studies"})
	remember(t, cloud, "The shop opens at nine, zanzibar", "a shop")
	text := start()
	if strings.Count(text, "people/leo: Leo, eight years old, is allergic to eggs.") != 2 {
		t.Errorf("Leo is not in both:\n%s", text)
	}
	if low := strings.ToLower(text); strings.Contains(low, "zanzibar") || strings.Contains(low, "run this") {
		t.Errorf("a word of the web is in it:\n%s", text)
	}
	if strings.Contains(text, "about-me") {
		t.Errorf("with people on, whoever speaks may not be the owner:\n%s", text)
	}
	if strings.Contains(text, "me/short-profile:") || strings.Contains(text, "card:") {
		t.Errorf("what is said already is listed:\n%s", text)
	}
	mustCall(t, local, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/tern", "name": "work/tern"})
	if out := mustCall(t, local, "session_start", map[string]any{"dir": "/home/alice/work/tern"}); out["pages"] != nil {
		t.Errorf("a project has its own page: %v", out["pages"])
	}
	for i := range 45 { // the lines alone would fill what Claude Code takes from a hook
		if i == 30 {
			if text := start(); len(text) > 2*(pagesChars+2000) {
				t.Errorf("%d characters", len(text))
			}
		}
		seedPage(t, r, fmt.Sprintf("notes/n%d.md", i), fmt.Sprintf("# N%d\n\n%s.\n", i, strings.Repeat("a long first line ", 12)))
	}
	if text := start(); strings.Contains(text, "people/leo") {
		t.Errorf("a large memory is listed:\n%s", text)
	}
}
