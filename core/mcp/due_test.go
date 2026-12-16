package mcp

import (
	"fmt"
	"testing"
	"time"
)

// The clock is 2026-12-16 12:00 UTC: in Kiritimati (UTC+14) it is already 2026-12-17, in Pacific/Pago_Pago (UTC-11) still the 16th.
var dueNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func page(front string) string { return "---\n" + front + "---\n# Page\n\nWhat the page says.\n" }

func seedDue(t *testing.T, r *rig) {
	t.Helper()
	for path, body := range map[string]string{
		"notes/ends-today.md": page("until: 2026-12-16\n"),                  // the day itself still holds
		"notes/ended.md":      page("until: 2026-12-15\n"),                  // expired, recent
		"notes/ended-old.md":  page("until: 2026-01-10\n"),                  // expired, long ago
		"notes/bad-until.md":  page("until: 2026-02-30\n"),                  // malformed: ignored
		"notes/c120.md":       page("checked: 2026-08-18\n"),                // exactly 120 days: not yet
		"notes/c121.md":       page("checked: 2026-08-17\norigin: [[x]]\n"), // 121 days
		"notes/c-bad.md":      page("checked: soon\n"),                      // malformed: ignored
		"notes/web.md":        page("origin: https://example.com/doc\n"),    // https origin, never checked
		"notes/web-fresh.md":  page("origin: https://example.com/a\nchecked: 2026-12-01\n"),
		"notes/words.md":      page("origin: a talk with Bob\n"), // not https
		"other/old.md":        page("checked: 2025-01-01\n"),
	} {
		if _, err := r.store.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
}

func paths(l any) []string {
	var out []string
	for _, x := range l.([]any) {
		out = append(out, x.(map[string]any)["path"].(string))
	}
	return out
}

func TestListDueOrdersByLatenessAndKeepsTheBoundaries(t *testing.T) {
	r := newRigWith(t, nil, func(c *Config) { c.Now = dueNow })
	seedDue(t, r)
	got := mustCall(t, r.session(t), "memory_list", map[string]any{"what": "due"})
	if fmt.Sprint(paths(got["expired"])) != "[notes/ended-old.md notes/ended.md]" {
		t.Errorf("expired = %v", got["expired"])
	}
	// never checked first, then the oldest check
	if fmt.Sprint(paths(got["to_check"])) != "[notes/web.md other/old.md notes/c121.md]" {
		t.Errorf("to_check = %v", got["to_check"])
	}
	c := got["to_check"].([]any)[2].(map[string]any)
	if c["days"] != float64(121) || c["checked"] != "2026-08-17" || c["origin"] != "[[x]]" {
		t.Errorf("c121 = %v", c)
	}
	if got["more"] != nil {
		t.Errorf("more = %v", got["more"])
	}
}

func TestListDueFolderAndLimit(t *testing.T) {
	r := newRigWith(t, nil, func(c *Config) { c.Now = dueNow })
	seedDue(t, r)
	s := r.session(t)
	got := mustCall(t, s, "memory_list", map[string]any{"what": "due", "folder": "other"})
	if len(paths(got["expired"])) != 0 || fmt.Sprint(paths(got["to_check"])) != "[other/old.md]" {
		t.Errorf("folder: %v", got)
	}
	got = mustCall(t, s, "memory_list", map[string]any{"what": "due", "limit": 1})
	if fmt.Sprint(paths(got["expired"])) != "[notes/ended-old.md]" || fmt.Sprint(paths(got["to_check"])) != "[notes/web.md]" {
		t.Errorf("limit: %v", got)
	}
	if got["more"] != "left out: 1 expired, 2 to check; pass a limit up to 1000, or name a folder" {
		t.Errorf("more = %v", got["more"])
	}
}

func TestListDueTakesTheDayFromTheAccountsZone(t *testing.T) {
	for zone, want := range map[string]string{"Pacific/Kiritimati": "[notes/ended-old.md notes/ended.md notes/ends-today.md]", "Pacific/Pago_Pago": "[notes/ended-old.md notes/ended.md]"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip("no tz database")
		}
		r := newRigWith(t, nil, func(c *Config) { c.Now = dueNow; c.Zone = loc })
		seedDue(t, r)
		if got := mustCall(t, r.session(t), "memory_list", map[string]any{"what": "due"}); fmt.Sprint(paths(got["expired"])) != want {
			t.Errorf("%s: expired = %v", zone, got["expired"])
		}
	}
}

func TestCloudAndUpkeepMayListWhatIsDue(t *testing.T) {
	r, cloud, local, up := cloudRigWith(t, func(c *Config) { c.Now = dueNow })
	seedDue(t, r)
	want := fmt.Sprint(paths(mustCall(t, local, "memory_list", map[string]any{"what": "due"})["expired"]))
	for name, s := range map[string]any{"cloud": cloud, "upkeep": up} {
		sess := cloud
		if name == "upkeep" {
			sess = up
		}
		_ = s
		got, failed := call(t, sess, "memory_list", map[string]any{"what": "due"})
		if failed || fmt.Sprint(paths(got["expired"])) != want {
			t.Errorf("%s: %v failed %v", name, got, failed)
		}
	}
}

func TestSessionStartCountsDuePagesOfTheProjectOnlyAndOnlyWhenThereAre(t *testing.T) {
	r, _, local, _ := cloudRigWith(t, func(c *Config) { c.Now = dueNow })
	if _, has := mustCall(t, local, "session_start", map[string]any{"project": "alpha"})["due_pages"]; has {
		t.Fatal("due_pages with nothing due")
	}
	for path, body := range map[string]string{
		"projects/alpha/card.md": "# Alpha\n\nThe card.\n",
		"projects/alpha/a.md":    page("until: 2026-12-10\n"), // expired 6 days ago
		"projects/alpha/old.md":  page("until: 2026-10-01\n"), // expired more than 30 days ago: not raised
		"projects/alpha/web.md":  page("origin: https://example.com/x\n"),
		"projects/beta/b.md":     page("until: 2026-12-10\n"), // another project
	} {
		if _, err := r.store.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	got := mustCall(t, local, "session_start", map[string]any{"project": "alpha"})["due_pages"].(map[string]any)
	if got["expired"] != float64(1) || got["to_check"] != float64(1) {
		t.Errorf("due_pages = %v", got)
	}
}
