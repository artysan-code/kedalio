package mcp

import (
	"strings"
	"testing"
)

func TestWriteRefusesADayThatDoesNotExistAndKeepsAMalformedOneEditable(t *testing.T) {
	r := newRig(t, nil)
	s := r.session(t)
	body := func(until, extra string) string {
		return "---\nuntil: " + until + "\n---\n# Plan\n\nWhat the plan is.\n\nThe plan holds for now." + extra + "\n"
	}
	out, failed := call(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/plan.md", "base_rev": 0, "body": body("2026-02-30", "")})
	if !failed {
		t.Fatalf("a day that does not exist was written: %v", out)
	}
	issue := out["errors"].([]any)[0].(map[string]any)
	if issue["field"] != "until" || issue["problem"] == "" || !strings.Contains(issue["fix"].(string), "YYYY-MM-DD") {
		t.Errorf("issue = %v", issue)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/plan.md", "base_rev": 0, "body": body("2026-12-31", "")})
	// a page that holds a malformed value from before stays editable: the old code could write it
	if _, err := r.store.Write(ctx, "notes/old.md", body("soon", ""), "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "notes/old.md", "find": "holds for now.", "replace": "holds for now, and more."})
	if out, failed := call(t, s, "memory_write", map[string]any{"op": "edit", "path": "notes/old.md", "find": "until: soon", "replace": "until: later"}); !failed {
		t.Errorf("a changed malformed day was written: %v", out)
	}
}

func TestUpkeepKeepsThePageFactsOfWhatItRewritesAndDeletes(t *testing.T) {
	r, _ := upkeepRig(t, false)
	page := "---\norigin: https://example.com/doc\nchecked: 2026-11-01\nuntil: 2027-01-31\naka: [Cottura]\nstatus: current\n---\n" + cooking
	if _, err := r.store.Write(ctx, "notes/cooking.md", page, "owner"); err != nil {
		t.Fatal(err)
	}
	up := r.upkeepSession(t)
	for _, key := range []string{"origin", "checked", "until", "aka", "status"} {
		var lines []string
		for _, l := range strings.Split(page, "\n") {
			if !strings.HasPrefix(l, key+":") {
				lines = append(lines, l)
			}
		}
		out, failed := call(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "base_rev": 1, "body": strings.Join(lines, "\n")})
		if !failed || !strings.Contains(problemOf(out), key) {
			t.Errorf("%s removed: %v, failed %v", key, out, failed)
		}
	}
	changed := strings.Replace(page, "until: 2027-01-31", "until: 2028-01-31", 1)
	if out, failed := call(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "base_rev": 1, "body": changed}); !failed {
		t.Errorf("until changed by the upkeep: %v", out)
	}
	// the text may change, the keys stay
	same := strings.Replace(page, "Alice bakes", "Alice bakes, always,", 1)
	if out, failed := call(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "base_rev": 1, "body": same + "\nAlice bakes, always, sourdough bread on Sunday mornings.\n", "kept_in": []string{}}); failed && strings.Contains(problemOf(out), "front matter") {
		t.Errorf("keys kept, refused: %v", out)
	}
}

func TestUpkeepMarkingALineInferredIsNotLosingIt(t *testing.T) {
	r, _ := upkeepRig(t, false)
	if _, err := r.store.Write(ctx, "notes/cooking.md", cooking, "owner"); err != nil {
		t.Fatal(err)
	}
	up := r.upkeepSession(t)
	marked := strings.Replace(cooking, "Alice bakes sourdough bread on Sunday mornings.", "Alice bakes sourdough bread on Sunday mornings. (inferred)", 1)
	out, failed := call(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "base_rev": 1, "body": marked})
	if failed {
		t.Errorf("the mark made the sentence lost: %v", out)
	}
}

func TestUpkeepMergeDeletesAPageOnlyWhenTheKeeperCarriesItsFacts(t *testing.T) {
	r, _ := upkeepRig(t, false)
	front := "---\norigin: https://example.com/doc\nuntil: 2027-01-31\n---\n"
	text := "# Plan\n\nWhat the plan is.\n\nThe plan holds for now.\n"
	for path, body := range map[string]string{"notes/plan.md": "# Plan\n\nWhat the plan is.\n\nThe plan holds for now.\n", "notes/plan-copy.md": front + text} {
		if _, err := r.store.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	up := r.upkeepSession(t)
	args := map[string]any{"what": "page", "path": "notes/plan-copy.md", "kept_in": []string{"notes/plan.md"}}
	out, failed := call(t, up, "memory_delete", args)
	if !failed || !strings.Contains(problemOf(out), "origin") {
		t.Fatalf("a page with facts was deleted into one without: %v, failed %v", out, failed)
	}
	if _, err := r.store.Write(ctx, "notes/plan.md", front+text, "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, up, "memory_delete", args)
}

func TestUpkeepKeyMovesOnlyToAPageThatTookTheText(t *testing.T) {
	r, _ := upkeepRig(t, false)
	front := "---\nchecked: 2026-11-01\n---\n"
	text := "# Plan\n\nWhat the plan is.\n\nThe plan holds for now.\n"
	for path, body := range map[string]string{
		"notes/plan-copy.md": front + text,
		"notes/plan.md":      "# Plan\n\nWhat the plan is.\n\nThe plan holds for now.\n",
		"notes/other.md":     front + "# Other\n\nSomething else entirely.\n\nIt has nothing to do with the plan.\n",
	} {
		if _, err := r.store.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	up := r.upkeepSession(t)
	// an unrelated page that holds the same checked does not count
	args := map[string]any{"what": "page", "path": "notes/plan-copy.md", "kept_in": []string{"notes/other.md", "notes/plan.md"}}
	if out, failed := call(t, up, "memory_delete", args); !failed || !strings.Contains(problemOf(out), "checked") {
		t.Fatalf("an unrelated page took the key: %v", out)
	}
	// the page the text went to, with the key, does
	if _, err := r.store.Write(ctx, "notes/plan.md", front+text, "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, up, "memory_delete", args)
}

func TestUpkeepSeesTheNinthAkaAndNeverAddsUntilOrStatus(t *testing.T) {
	r, _ := upkeepRig(t, false)
	aka := "aka: [a1, a2, a3, a4, a5, a6, a7, a8, a9]\n"
	if _, err := r.store.Write(ctx, "notes/cooking.md", "---\n"+aka+"---\n"+cooking, "owner"); err != nil {
		t.Fatal(err)
	}
	up := r.upkeepSession(t)
	cut := "---\naka: [a1, a2, a3, a4, a5, a6, a7, a8]\n---\n" + cooking
	if out, failed := call(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "base_rev": 1, "body": cut}); !failed || !strings.Contains(problemOf(out), "aka") {
		t.Errorf("the ninth aka was dropped unseen: %v", out)
	}
	for _, line := range []string{"until: 2027-01-31", "status: obsolete"} {
		out, failed := call(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "base_rev": 1, "body": "---\n" + aka + line + "\n---\n" + cooking})
		if !failed || !strings.Contains(problemOf(out), strings.Split(line, ":")[0]) {
			t.Errorf("the upkeep added %q: %v", line, out)
		}
	}
}

func TestImportWarnsOfADayThatDoesNotExistAndDoesNotRefuseIt(t *testing.T) {
	if w := ImportWarnings("notes/a.md", "---\nuntil: soon\n---\n# A\n"); len(w) != 1 || !strings.HasPrefix(w[0], "until:") {
		t.Errorf("warnings = %v", w)
	}
	if w := ImportWarnings("notes/a.md", "---\nuntil: 2027-01-31\n---\n# A\n"); len(w) != 0 {
		t.Errorf("warnings = %v", w)
	}
}
