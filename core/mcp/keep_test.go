package mcp

import (
	"strings"
	"testing"
)

const keepRules = "---\nblock: [Bluebird, \"salary of the team\"]\n---\n# What not to keep\n\nThings I do not want in my memory.\n\n- Anything about my health.\n- The client Bluebird's internal prices.\n"

func wasRefused(out map[string]any, failed bool) bool { return failed || out["refused"] == true }

func TestWhatNotToKeepBlocksTheExactWordsAndSaysSo(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	// no rules page: nothing is blocked
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/free.md", "base_rev": 0, "body": "# Free\n\nBluebird is mentioned here.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/what-not-to-keep.md", "base_rev": 0, "body": keepRules})
	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/x.md", "base_rev": 0, "body": "# X\n\nThe prices of bluebird, in euro.\n"})
	if !wasRefused(out, failed) || !strings.Contains(problems(out), "Bluebird") || !strings.Contains(problems(out), "tell the owner") {
		t.Fatalf("a blocked word was saved: %v", out)
	}
	for _, body := range []string{"# X\n\nThe Salary Of The Team is high.\n"} {
		if out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/y.md", "base_rev": 0, "body": body}); !wasRefused(out, failed) {
			t.Errorf("a blocked phrase was saved: %v", out)
		}
	}
	// whole words only: a longer word is another word
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/z.md", "base_rev": 0, "body": "# Z\n\nBluebirds fly. Team salary of the others.\n"})
	// the page that was there before the rule stays editable; a new mention does not get in
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "notes/free.md", "find": "is mentioned", "replace": "is named"})
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "edit", "path": "notes/free.md", "find": "here.", "replace": "here, Bluebird and salary of the team."}); !wasRefused(out, failed) {
		// Bluebird was there already; the phrase is new
		t.Errorf("a new blocked phrase on an old page: %v", out)
	}
	// the other ways to write (a clean text goes through each, so a refusal below is the rule's)
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "about": "Notes", "text": "Prefers tea"})
	mustCall(t, s, "memory_write", map[string]any{"op": "append", "where": "diary", "text": "Talked about tea"})
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "remember", "about": "Notes", "text": "Bluebird wants a discount"}); !wasRefused(out, failed) {
		t.Errorf("remember: %v", out)
	}
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "append", "where": "diary", "text": "Talked about Bluebird"}); !wasRefused(out, failed) {
		t.Errorf("append: %v", out)
	}
	if out, failed := call(t, s, "tasks_save", map[string]any{"title": "Call Bluebird"}); !wasRefused(out, failed) || !strings.Contains(problems(out), "Bluebird") {
		t.Errorf("a task: %v", out)
	}
	mustCall(t, s, "tasks_save", map[string]any{"title": "Call the client"})
	// the rules page itself holds the words
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "me/what-not-to-keep.md", "find": "Anything about my health.", "replace": "Anything about my health, Bluebird."})
}

func TestSessionStartHandsOverTheRulesTheProfileAndTheSkills(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	bare := mustCall(t, s, "session_start", map[string]any{})
	for _, k := range []string{"keep", "profile", "skills"} {
		if _, ok := bare[k]; ok {
			t.Errorf("%s is there with nothing learned: %v", k, bare[k])
		}
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/what-not-to-keep.md", "base_rev": 0, "body": keepRules})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/profile.md", "base_rev": 0, "body": "# Profile\n\nHow the owner works.\n\nShort sentences, goals first.\n"})
	big := "# Profile\n\nHow the owner works.\n\n" + strings.Repeat("word ", 300) + "\n"
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "edit", "path": "me/profile.md", "find": "Short sentences, goals first.", "replace": strings.Repeat("word ", 300)}); !wasRefused(out, failed) || !strings.Contains(problems(out), "profile stays short") {
		t.Errorf("a long profile: %v (%s)", out, big[:10])
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "skills/paid-ads.md", "base_rev": 0, "body": skillBody("Paid ads", "")})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "skills/lead-forms.md", "base_rev": 0, "body": skillBody("Lead forms", "")})
	dir := "/home/alice/work/shop"
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": dir, "name": "work/shop"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/shop", "base_rev": 0, "body": "# work/shop\n\nThe shop.\n\nUses [[skills/paid-ads]].\n"})
	out := mustCall(t, s, "session_start", map[string]any{"dir": dir})
	keep := out["keep"].(map[string]any)
	if !strings.Contains(keep["rules"].(string), "Anything about my health") || keep["blocked"].([]any)[0] != "Bluebird" {
		t.Errorf("keep = %v", keep)
	}
	if p := out["profile"].(map[string]any)["text"].(string); !strings.Contains(p, "goals first") {
		t.Errorf("profile = %v", p)
	}
	sk := out["skills"].(map[string]any)
	linked := sk["linked"].([]any)
	if sk["count"] != float64(2) || len(linked) != 1 || linked[0].(map[string]any)["path"] != "skills/paid-ads.md" ||
		!strings.Contains(linked[0].(map[string]any)["line"].(string), "paid ads") {
		t.Errorf("skills = %v", sk)
	}
	// a project that links none still hears that skills exist
	if out := mustCall(t, s, "session_start", map[string]any{}); out["skills"].(map[string]any)["linked"] != nil {
		t.Errorf("no project, linked = %v", out["skills"])
	}
}
