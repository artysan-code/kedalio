package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/db"
	"kedalio/core/features"
	"kedalio/core/memory"
	"kedalio/core/tasks"
)

// asofRig is a server with the real feature registry (asof off) and a memory with pages kept on different days: the
// revisions are dated with SetStamps, since the store's own clock is the real one.
func asofRig(t *testing.T) (*rig, *features.Store) {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st, err := features.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := memory.NewAsOfCache(t.TempDir(), memory.AsOfBuild{Prepare: tasks.Migrate, Tasks: tasks.Index{Me: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Close)
	r := newRigWith(t, nil, func(c *Config) { c.Features = st; c.AsOf = cache })
	day := func(path, body, when string) {
		t.Helper()
		if _, err := r.store.Write(ctx, path, body, "owner"); err != nil {
			t.Fatal(err)
		}
		if err := r.store.SetStamps(ctx, path, "", when, ""); err != nil {
			t.Fatal(err)
		}
	}
	day("notes/plants.md", "# Plants\n\nThe ficus lives by the window.", "2026-03-01T09:00:00Z")
	day("notes/invoice.md", "# Invoice\n\nInvoice number seven is unpaid.", "2026-03-01T09:00:00Z")
	day("notes/plants.md", "# Plants\n\nThe ficus moved to the kitchen.", "2026-03-03T09:00:00Z")
	if err := r.store.Remove(ctx, "notes/invoice.md", "owner"); err != nil {
		t.Fatal(err)
	}
	day("notes/garden.md", "# Garden\n\nThe garden has a lemon tree.", "2026-03-03T09:00:00Z")
	return r, st
}

func TestAsOfIsAbsentAndRefusedWhileTheFeatureIsOff(t *testing.T) {
	r, _ := asofRig(t)
	s := r.session(t)
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range res.Tools {
		if b, _ := json.Marshal(tl); strings.Contains(string(b), "as_of") {
			t.Errorf("%s mentions as_of while off", tl.Name)
		}
	}
	if strings.Contains(s.InitializeResult().Instructions, "as_of") {
		t.Error("the instructions mention as_of while off")
	}
	out, failed := call(t, s, "memory_recall", map[string]any{"query": "ficus", "as_of": "2026-03-02"})
	if !failed || !strings.Contains(toJSON(out), "asof") {
		t.Errorf("as_of while off: failed=%v %v", failed, out)
	}
}

func TestAsOfAnswersFromThePastDayOverTheTool(t *testing.T) {
	r, st := asofRig(t)
	if err := st.SetOn(ctx, "asof", true); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	res, _ := s.ListTools(ctx, nil)
	listed := false
	for _, tl := range res.Tools {
		if b, _ := json.Marshal(tl.InputSchema); tl.Name == "memory_recall" && strings.Contains(string(b), "as_of") {
			listed = true
		}
	}
	if !listed || !strings.Contains(s.InitializeResult().Instructions, "as_of") {
		t.Fatalf("as_of is not offered while on: list %v", listed)
	}
	got := mustCall(t, s, "memory_recall", map[string]any{"query": "ficus", "as_of": "2026-03-02"})
	if got["as_of"] != "2026-03-02 (UTC)" {
		t.Errorf("as_of: %v", got["as_of"])
	}
	text := toJSON(got)
	if !strings.Contains(text, "by the window") || strings.Contains(text, "kitchen") || !strings.Contains(text, "collection documents are not included") {
		t.Errorf("recall of day 2: %s", text)
	}
	// search: a page created later is absent, a page deleted later is there
	later := mustCall(t, s, "memory_recall", map[string]any{"query": "lemon", "mode": "search", "as_of": "2026-03-02"})
	if rs, _ := later["results"].([]any); len(rs) != 0 || later["as_of"] != "2026-03-02 (UTC)" {
		t.Errorf("search finds a page created after the day: %v", later)
	}
	gone := mustCall(t, s, "memory_recall", map[string]any{"query": "unpaid", "mode": "search", "as_of": "2026-03-02"})
	if rs, _ := gone["results"].([]any); len(rs) != 1 {
		t.Errorf("search misses a page deleted after the day: %v", gone)
	}
	// without as_of nothing changes: the live memory, no as_of in the answer
	live := mustCall(t, s, "memory_recall", map[string]any{"query": "ficus"})
	if _, has := live["as_of"]; has || !strings.Contains(toJSON(live), "kitchen") {
		t.Errorf("live recall: %v", live)
	}
	// a bad day, a future day, a day with nothing yet, version beside it
	for _, day := range []string{"2026-13-01", "next week", "2999-01-01"} {
		if out, failed := call(t, s, "memory_recall", map[string]any{"query": "ficus", "as_of": day}); !failed {
			t.Errorf("%q accepted: %v", day, out)
		}
	}
	if _, failed := call(t, s, "memory_recall", map[string]any{"query": "x", "mode": "search", "version": "1", "as_of": "2026-03-02"}); !failed {
		t.Error("version with as_of accepted")
	}
	none := mustCall(t, s, "memory_recall", map[string]any{"query": "ficus", "as_of": "2026-01-01"})
	if !strings.Contains(toJSON(none), "nothing was kept yet") {
		t.Errorf("before the first revision: %v", none)
	}
}

func TestAsOfTasksAreTheOnesOfThatDay(t *testing.T) {
	r, st := asofRig(t)
	if err := st.SetOn(ctx, "asof", true); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	old := mustCall(t, s, "tasks_save", map[string]any{"title": "Water the ficus"})
	oldPath := "tasks/" + old["id"].(string) + ".md"
	if err := r.store.SetStamps(ctx, oldPath, "", "2026-03-01T10:00:00Z", ""); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "tasks_save", map[string]any{"title": "Prune the lemon"}) // made now: after the day
	got := mustCall(t, s, "memory_recall", map[string]any{"query": "ficus", "mode": "search", "include_tasks": true, "as_of": "2026-03-02"})
	text := toJSON(got)
	if !strings.Contains(text, "Water the ficus") {
		t.Errorf("a task of the day is missing: %s", text)
	}
	other := mustCall(t, s, "memory_recall", map[string]any{"query": "lemon", "mode": "search", "include_tasks": true, "as_of": "2026-03-02"})
	if strings.Contains(toJSON(other), "Prune the lemon") {
		t.Errorf("a task made after the day is in: %v", other)
	}
}

func TestAsOfAnswerHasNoRemindersEvenWhenTheyAreOn(t *testing.T) {
	r, st := remindersRig(t)
	cache, err := memory.NewAsOfCache(t.TempDir(), memory.AsOfBuild{Prepare: tasks.Migrate, Tasks: tasks.Index{Me: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Close)
	r.srv.cfg.AsOf = cache
	if err := st.SetMany(ctx, map[string]bool{"reminders": true, "asof": true}); err != nil {
		t.Fatal(err)
	}
	s := r.session(t)
	live := mustCall(t, s, "memory_recall", map[string]any{"query": "invoice tool"})
	if rs, _ := live["reminders"].([]any); len(rs) == 0 {
		t.Fatalf("the live answer has no reminders, the test proves nothing: %v", live)
	}
	past := mustCall(t, s, "memory_recall", map[string]any{"query": "invoice tool", "as_of": time.Now().UTC().Format("2006-01-02")})
	if _, has := past["reminders"]; has {
		t.Errorf("a past day's answer carries reminders: %v", past["reminders"])
	}
	if len(past["pages"].([]any)) == 0 {
		t.Errorf("the past day's answer is empty: %v", past)
	}
}

func TestAsOfACloudClientGetsTheSameRulesAsTheOwner(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st, err := features.New(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := memory.NewAsOfCache(t.TempDir(), memory.AsOfBuild{Prepare: tasks.Migrate, Tasks: tasks.Index{Me: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Close)
	r, cloud, local, _ := cloudRigWith(t, func(c *Config) { c.Features = st; c.AsOf = cache })
	if _, err := r.store.Write(ctx, "notes/plants.md", "# Plants\n\nThe ficus lives by the window.", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := r.store.SetStamps(ctx, "notes/plants.md", "", "2026-03-01T09:00:00Z", ""); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"query": "ficus", "as_of": "2026-03-02"}
	for name, s := range map[string]*sdk.ClientSession{"cloud": cloud, "local": local} {
		if _, failed := call(t, s, "memory_recall", args); !failed {
			t.Errorf("%s: as_of accepted while the feature is off", name)
		}
	}
	if err := st.SetOn(ctx, "asof", true); err != nil {
		t.Fatal(err)
	}
	a, b := mustCall(t, cloud, "memory_recall", args), mustCall(t, local, "memory_recall", args)
	if toJSON(a) != toJSON(b) || a["as_of"] != "2026-03-02 (UTC)" || !strings.Contains(toJSON(a), "by the window") {
		t.Errorf("cloud and owner differ:\n%v\n%v", a, b)
	}
}
