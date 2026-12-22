package mcp

import (
	"fmt"
	"strings"
	"testing"
)

func inboxLine(t *testing.T, r *rig, text string) {
	t.Helper()
	mustCall(t, r.session(t), "memory_write", map[string]any{"op": "append", "where": "inbox", "text": text})
}

func waitingOf(out map[string]any) []string {
	var texts []string
	list, _ := out["waiting"].([]any)
	for _, w := range list {
		texts = append(texts, w.(map[string]any)["text"].(string))
	}
	return texts
}

func noted(out map[string]any, part string) bool {
	list, _ := out["notes"].([]any)
	for _, n := range list {
		if strings.Contains(n.(string), part) {
			return true
		}
	}
	return false
}

func TestRecallWaiting(t *testing.T) {
	r := newRig(t, nil)
	seedPage(t, r, "notes/espresso.md", "# Espresso\n\nStrong espresso, no sugar, in the morning.\n")
	inboxLine(t, r, "Espresso beans come from the corner shop")
	inboxLine(t, r, "Grinder burrs were changed")
	inboxLine(t, r, "Perché il caffè è amaro")
	s := r.session(t)

	// with pages, an entry holds at least half of the content terms
	out := mustCall(t, s, "memory_recall", map[string]any{"query": "espresso sugar morning"})
	if len(out["pages"].([]any)) == 0 || len(waitingOf(out)) != 0 || noted(out, "not sorted") {
		t.Errorf("one term in three: %v", out)
	}
	out = mustCall(t, s, "memory_recall", map[string]any{"query": "espresso beans"})
	if w := waitingOf(out); len(w) != 1 || !strings.Contains(w[0], "corner shop") || !noted(out, "not sorted") {
		t.Errorf("half of the terms: %v", out)
	}
	// accents do not count
	out = mustCall(t, s, "memory_recall", map[string]any{"query": "perche caffe"})
	if w := waitingOf(out); len(w) != 1 {
		t.Errorf("folded: %v", out)
	}
	// with no page, one term is enough
	out = mustCall(t, s, "memory_recall", map[string]any{"query": "burrs zanzibar quokka"})
	if w := waitingOf(out); len(w) != 1 {
		t.Errorf("no page: %v", out)
	}
	// nothing matches: how many wait, and where
	out = mustCall(t, s, "memory_recall", map[string]any{"query": "zanzibar quokka"})
	if len(waitingOf(out)) != 0 || !noted(out, ": 3;") || !noted(out, "inbox/inbox.md") {
		t.Errorf("nothing matched: %v", out)
	}
	// search is not recall
	if found := mustCall(t, s, "memory_recall", map[string]any{"query": "burrs", "mode": "search"}); found["waiting"] != nil {
		t.Errorf("search: %v", found)
	}
}

func TestRecallWaitingIsThreeAtMostBestThenNewestAndClipped(t *testing.T) {
	r := newRig(t, nil)
	inboxLine(t, r, "walnut bread "+strings.Repeat("long ", 150))
	for i := range 4 {
		inboxLine(t, r, fmt.Sprintf("walnut number %d", i))
	}
	w := waitingOf(mustCall(t, r.session(t), "memory_recall", map[string]any{"query": "walnut bread"}))
	if len(w) != 3 || !strings.HasPrefix(w[0], "walnut bread") || w[1] != "walnut number 3" || w[2] != "walnut number 2" {
		t.Fatalf("waiting = %q", w)
	}
	if n := len([]rune(w[0])); n > 320 {
		t.Errorf("%d characters", n)
	}
}

// What waits answers the question: it is not counted as unanswered.
func TestRecallAnsweredByWaitingIsNotUnanswered(t *testing.T) {
	r := newRig(t, nil)
	logRig(t, r, nil)
	inboxLine(t, r, "walnut bread")
	s := r.session(t)
	mustCall(t, s, "memory_recall", map[string]any{"query": "walnut"})
	mustCall(t, s, "memory_recall", map[string]any{"query": "zanzibar"})
	asked := fmt.Sprint(mustCall(t, s, "memory_list", map[string]any{"what": "unanswered"}))
	if strings.Contains(asked, "walnut") || !strings.Contains(asked, "zanzibar") {
		t.Errorf("unanswered = %s", asked)
	}
}
