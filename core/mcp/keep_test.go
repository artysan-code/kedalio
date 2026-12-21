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
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/short-profile.md", "base_rev": 0, "body": "# Profile\n\nHow the owner works.\n\nShort sentences, goals first.\n"})
	big := "# Profile\n\nHow the owner works.\n\n" + strings.Repeat("word ", 300) + "\n"
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "edit", "path": "me/short-profile.md", "find": "Short sentences, goals first.", "replace": strings.Repeat("word ", 300)}); !wasRefused(out, failed) || !strings.Contains(problems(out), "profile stays short") {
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
	// the profile travels with what a rule in it is worth: a rule of the owner's own guides the assistant, never binds them
	if n, _ := out["profile"].(map[string]any)["note"].(string); n != ownRulesNote {
		t.Errorf("the profile came without the note on the owner's own rules: %q", n)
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

func TestKeepRulesFieldsOldPagesAndShortWords(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/what-not-to-keep.md", "base_rev": 0, "body": keepRules})
	// the fields that are not the title count too
	for _, args := range []map[string]any{
		{"title": "Call", "labels": []any{"Bluebird"}},
		{"title": "Call", "waiting_on": "Bluebird"},
		{"title": "Call", "notes": "# Call\n\nAbout Bluebird.\n"},
	} {
		if out, failed := call(t, s, "tasks_save", args); !wasRefused(out, failed) || !strings.Contains(problems(out), "Bluebird") {
			t.Errorf("%v: %v", args, out)
		}
	}
	// a word is at least three letters
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "edit", "path": "me/what-not-to-keep.md", "find": "Bluebird, \"salary", "replace": "Bluebird, ab, \"salary"}); !wasRefused(out, failed) || !strings.Contains(problems(out), "too short") {
		t.Errorf("a short word: %v", out)
	}
	// a profile that was longer already stays editable, and may not grow
	long := strings.Repeat("word ", 300)
	if _, err := r.store.Write(ctx, "me/short-profile.md", "# Profile\n\nHow the owner works.\n\n"+long+"\n", "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "me/short-profile.md", "find": "How the owner works.", "replace": "How the owner works, said better."})
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "edit", "path": "me/short-profile.md", "find": "How the owner works.", "replace": "How the owner works. " + strings.Repeat("more ", 30)}); !wasRefused(out, failed) {
		t.Errorf("a longer profile: %v", out)
	}
}

func TestKeepPagesOfAnItalianMemory(t *testing.T) {
	r := newLangRig(t, "Italian")
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "io/cosa-non-tenere.md", "base_rev": 0, "body": "---\nblock: [Gabbiano]\n---\n# Cosa non tenere\n\nNiente sulla salute.\n"})
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": "note/x.md", "base_rev": 0, "body": "# X\n\nIl cliente Gabbiano.\n"}); !wasRefused(out, failed) || !strings.Contains(problems(out), "Gabbiano") {
		t.Errorf("italian block: %v", out)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "io/profilo-breve.md", "base_rev": 0, "body": "# Profilo\n\nCome lavora.\n"})
	if out := mustCall(t, s, "session_start", map[string]any{}); out["keep"] == nil || out["profile"] == nil {
		t.Errorf("italian session_start: %v", out)
	}
}

// A restore puts back an older body whole: it goes through the same rules as a write, so it cannot bring back a word the
// owner has since asked not to keep, while a clean old version is still restorable.
func TestRestoreCannotBringBackABlockedWord(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/old.md", "base_rev": 0, "body": "# Old\n\nBluebird is a client.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/old.md", "base_rev": 1, "body": "# Old\n\nA client.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/clean.md", "base_rev": 0, "body": "# Clean\n\nFirst.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/clean.md", "base_rev": 1, "body": "# Clean\n\nSecond.\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "me/what-not-to-keep.md", "base_rev": 0, "body": keepRules})
	out, failed := call(t, s, "memory_write", map[string]any{"op": "restore", "path": "notes/old.md", "rev": 1})
	if !wasRefused(out, failed) || !strings.Contains(problems(out), "Bluebird") || !strings.Contains(problems(out), "tell the owner") {
		t.Fatalf("a blocked word came back by a restore: %v", out)
	}
	if out := mustCall(t, s, "memory_read", map[string]any{"path": "notes/old.md"}); strings.Contains(wordsOf(out), "bluebird") {
		t.Fatalf("the page holds the blocked word: %v", out)
	}
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "restore", "path": "notes/clean.md", "rev": 1}); out["restored"] != "notes/clean.md" {
		t.Fatalf("a clean version is not restorable: %v", out)
	}
}
