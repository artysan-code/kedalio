package mcp

import (
	"strings"
	"testing"
	"time"

	"kedalio/core/memory"
)

// The worklist offered, night after night, items the upkeep could not finish: long pages it may not write, a week whose
// page already stood, inbox entries with nothing to place. Each run left them, and the next run got them again.

func TestUpkeepHubsLeaveOutPagesTheUpkeepMayNotWrite(t *testing.T) {
	for _, areas := range []memory.Areas{memory.AreasEN, memory.AreasIT} {
		r, _ := upkeepRigIn(t, false, areas)
		s := r.session(t)
		long := "# Page\n\nA page.\n\n## One\n\n" + strings.Repeat("word ", 700) + "\n\n## Two\n\nmore\n"
		for _, p := range []string{areas.Self + "/preferences.md", "views/big.md", areas.Projects + "/demo/card.md", areas.Notes + "/big.md"} {
			if _, err := r.store.Write(ctx, p, long, "owner"); err != nil {
				t.Fatal(p, err)
			}
		}
		items := mustCall(t, s, "memory_upkeep", map[string]any{"op": "worklist", "job": "hubs"})["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["path"] != areas.Notes+"/big.md" {
			t.Errorf("%s: hubs = %v", areas.Self, items)
		}
	}
}

func TestUpkeepDismissedWeekComesBackOnlyWhenADayChanges(t *testing.T) {
	r, _ := upkeepRig(t, false)
	s := r.session(t)
	day := func(name, line string) {
		t.Helper()
		if _, err := r.store.Write(ctx, "diary/"+name+".md", "# "+name+"\n\nWhat happened.\n\n- 10:00 "+line+"\n", "owner"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	due := func() int {
		t.Helper()
		return len(mustCall(t, s, "memory_upkeep", map[string]any{"op": "worklist", "job": "weeks"})["items"].([]any))
	}
	// the week page is written, then a day a moment later: the page stands, but the day is newer
	if _, err := r.store.Write(ctx, "diary/weeks/2026-w41.md", "# 2026-W41\n\n- One.\n- Two.\n- Three.\n", "owner"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	day("2026-10-07", "something happened")
	if due() != 1 {
		t.Fatal("the day is newer than its week page: it should be due")
	}
	mustCall(t, s, "memory_upkeep", map[string]any{"op": "dismiss", "job": "weeks", "items": []string{"2026-W41"}})
	if n := due(); n != 0 {
		t.Fatalf("a dismissed week is offered again: %d", n)
	}
	if c := mustCall(t, s, "memory_upkeep", map[string]any{"op": "worklist"})["counts"].(map[string]any)["weeks"]; c != float64(0) {
		t.Errorf("counts.weeks = %v", c)
	}
	cur, _ := r.store.Get(ctx, "diary/2026-10-07.md")
	if _, err := r.store.WriteAt(ctx, cur.Path, cur.Body+"- 18:00 a late line\n", "owner", cur.Rev); err != nil {
		t.Fatal(err)
	}
	if due() != 1 {
		t.Error("a day changed after the dismissal: the week should be due again")
	}
	if _, failed := call(t, s, "memory_upkeep", map[string]any{"op": "dismiss", "job": "weeks", "items": []string{"2026-W02"}}); !failed {
		t.Error("a week that is not due was dismissed")
	}
}

func TestUpkeepDismissedInboxEntryStaysForTheOwner(t *testing.T) {
	r, _ := upkeepRig(t, false)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "placeholder"})
	mustCall(t, s, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "Alice drinks green tea every morning"})
	items := mustCall(t, s, "memory_upkeep", map[string]any{"op": "worklist", "job": "inbox"})["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("inbox = %v", items)
	}
	empty := items[0].(map[string]any)["key"].(string)
	mustCall(t, s, "memory_upkeep", map[string]any{"op": "dismiss", "job": "inbox", "items": []string{empty}})
	left := mustCall(t, s, "memory_upkeep", map[string]any{"op": "worklist", "job": "inbox"})["items"].([]any)
	if len(left) != 1 || left[0].(map[string]any)["key"] == empty {
		t.Errorf("left = %v", left)
	}
	// dismissing does not remove it: it is the one copy of what was said, and it waits for the owner
	if n, _ := r.srv.inboxCount(ctx); n != 2 {
		t.Errorf("inbox holds %d entries", n)
	}
}
