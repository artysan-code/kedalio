package mcp

import (
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
	"kedalio/core/vault"
)

// the placeholder redaction leaves is what the memory looks for in an older form of a line
func TestRedactionMarkIsTheVaultsPlaceholder(t *testing.T) {
	if !strings.HasPrefix(vault.Hidden, memory.HiddenMark) {
		t.Errorf("%q does not start with %q", vault.Hidden, memory.HiddenMark)
	}
}

func TestMemoryReadAuthorsMasksALineBeforeCuttingIt(t *testing.T) {
	mask := func(s string) string { return strings.ReplaceAll(s, "my secret key", "***") }
	r := newRig(t, mask)
	if _, err := r.store.Write(ctx, "notes/k.md", "one two three four five six seven my secret key tail\n", "owner"); err != nil {
		t.Fatal(err)
	}
	out := mustCall(t, r.session(t), "memory_read", map[string]any{"path": "notes/k.md", "authors": true})
	got := out["authors"].([]any)[0].(map[string]any)["text"].(string)
	if strings.Contains(got, "my") || strings.Contains(got, "secret") || !strings.Contains(got, "***") {
		t.Errorf("run text = %q", got)
	}
}

func TestMemoryReadAuthorsFollowsAMoveAndShowsTheDayInTheZone(t *testing.T) {
	now := time.Now()
	for _, zone := range []string{"Pacific/Kiritimati", "Pacific/Pago_Pago"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip("no tz database")
		}
		r := newRigWith(t, nil, func(c *Config) { c.Zone = loc })
		s := r.session(t)
		mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/old.md", "body": "# Old\n\nthe line\n"})
		mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": "notes/old.md", "to": "notes/new.md"})
		out := mustCall(t, s, "memory_read", map[string]any{"path": "notes/new.md", "authors": true})
		run := out["authors"].([]any)[0].(map[string]any)
		if run["path"] != "notes/old.md" || run["rev"] != float64(1) || run["by"] != "owner" {
			t.Errorf("%s: the move was not followed: %v", zone, out)
		}
		if want := now.In(loc).Format("2006-01-02"); run["day"] != want && run["day"] != time.Now().In(loc).Format("2006-01-02") {
			t.Errorf("%s: day = %v, the zone's is %s", zone, run["day"], want)
		}
		if !strings.Contains(out["note"].(string), "followed") {
			t.Errorf("%s: note = %v", zone, out["note"])
		}
	}
}

func TestMemoryReadAuthorsMaxCharsCutsTheRuns(t *testing.T) {
	r := newRig(t, nil)
	s := r.session(t)
	body := "# T\n"
	for i := range 12 {
		body += strings.Repeat("x", 40) + string(rune('a'+i)) + "\n"
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/t.md", "body": body})
	// one run per revision: edit every other line so runs alternate
	for i := range 6 {
		mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "notes/t.md", "find": strings.Repeat("x", 40) + string(rune('a'+2*i)), "replace": "edited " + string(rune('a'+2*i))})
	}
	all := mustCall(t, s, "memory_read", map[string]any{"path": "notes/t.md", "authors": true, "max_chars": 0})
	if all["truncated"] != nil || len(all["authors"].([]any)) < 8 {
		t.Fatalf("all = %v", all)
	}
	cut := mustCall(t, s, "memory_read", map[string]any{"path": "notes/t.md", "authors": true, "max_chars": 300})
	if cut["truncated"] == nil || len(cut["authors"].([]any)) >= len(all["authors"].([]any)) {
		t.Errorf("cut = %v", cut)
	}
}
