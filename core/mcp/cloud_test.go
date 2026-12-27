package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/db"
	"kedalio/core/projects"
	"kedalio/core/upkeep"
)

const (
	testCloudToken = "cloud-oauth-token-not-a-secret"
	testLocalToken = "local-oauth-token-not-a-secret"
)

// cloudRig is a server with OAuth on: testCloudToken is a client registered with the claude.ai callback (remote),
// testLocalToken one registered with a loopback redirect (Claude Code). The upkeep is on too, its token set.
func cloudRig(t *testing.T) (r *rig, cloud, local, up *sdk.ClientSession) {
	t.Helper()
	return cloudRigWith(t, nil)
}

// cloudRigWith is cloudRig with a change to the configuration, for a test that pins the clock or the zone.
func cloudRigWith(t *testing.T, tune func(*Config)) (r *rig, cloud, local, up *sdk.ClientSession) {
	t.Helper()
	r = newRigWith(t, nil, func(c *Config) {
		d, err := db.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { d.Close() })
		if err := projects.Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		if err := upkeep.Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		c.Ops = &Ops{Projects: projects.New(d)}
		c.Upkeep = &Upkeep{DB: d}
		c.UpkeepToken = testUpkeepToken
		c.Verify = func(_ context.Context, tok string) bool { return tok == testCloudToken || tok == testLocalToken }
		c.Client = func(_ context.Context, tok string) (string, bool) {
			switch tok {
			case testCloudToken:
				return "Claude", true
			case testLocalToken:
				return "Claude Code", false
			}
			return "", false
		}
		if tune != nil {
			tune(c)
		}
	})
	var sessions []*sdk.ClientSession
	for _, tok := range []string{testCloudToken, testLocalToken, testUpkeepToken} {
		s, err := r.connect(t, tok)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		sessions = append(sessions, s)
	}
	return r, sessions[0], sessions[1], sessions[2]
}

func listedTools(t *testing.T, s *sdk.ClientSession) []string {
	t.Helper()
	res, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	return names
}

func TestCloudClientListsOnlyTheToolsItMayCallAndALocalOneListsThemAll(t *testing.T) {
	r, cloud, local, _ := cloudRig(t)
	got := listedTools(t, cloud)
	var want []string
	for name := range cloudMay {
		want = append(want, name)
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("a cloud client lists %v, want %v", got, want)
	}
	if all := listedTools(t, local); len(all) != len(r.srv.tools) {
		t.Errorf("a local client lists %d tools, the server has %d", len(all), len(r.srv.tools))
	}
	if owner := listedTools(t, r.session(t)); len(owner) != len(r.srv.tools) {
		t.Errorf("the owner lists %d tools", len(owner))
	}
}

func TestCloudClientCannotCallWhatTheOwnerKeeps(t *testing.T) {
	r, cloud, _, _ := cloudRig(t)
	if _, err := r.store.Write(ctx, "notes/tea.md", teaPage, "owner"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"memory_delete", map[string]any{"what": "page", "path": "notes/tea.md"}},
		{"memory_sources", map[string]any{"op": "save", "name": "x"}},
		{"memory_upkeep", map[string]any{"op": "worklist"}},
		{"projects_link", map[string]any{"op": "ignore", "dir": "/srv/x"}},
		{"settings_set", map[string]any{"key": "tasks.stalled", "value": 3}},
	} {
		// not on its server at all: called by name, the SDK answers that there is no such tool
		if res, err := cloud.CallTool(ctx, &sdk.CallToolParams{Name: c.tool, Arguments: c.args}); err == nil && !res.IsError {
			t.Errorf("%s ran for a cloud client", c.tool)
		}
		// and the handler's gate would refuse it all the same
		if no := cloudPolicy.allowed(c.tool); no == nil || !strings.Contains(no[0].Problem, "not for a cloud client") {
			t.Errorf("%s: the policy allows it: %v", c.tool, no)
		}
	}
	if d, _ := r.store.Get(ctx, "notes/tea.md"); d == nil || d.Rev != 1 {
		t.Errorf("the page changed: %+v", d)
	}
}

func TestCloudClientReadsEverything(t *testing.T) {
	r, cloud, _, _ := cloudRig(t)
	if _, err := r.store.Write(ctx, "notes/tea.md", teaPage, "owner"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, r.session(t), "tasks_save", map[string]any{"title": "Call Bob"})
	for tool, args := range map[string]map[string]any{
		"memory_recall": {"query": "tea"}, "memory_read": {"path": "notes/tea.md"}, "memory_list": {"what": "health"},
		"tasks_brief": {}, "tasks_list": {}, "session_start": {"dir": "/srv/x"}, "settings_get": {},
	} {
		if out, failed := call(t, cloud, tool, args); failed {
			t.Errorf("%s refused: %v", tool, out)
		}
	}
}

func TestCloudClientWritesOnThePagesOfTheWebOnly(t *testing.T) {
	r, cloud, _, _ := cloudRig(t)
	if _, err := r.store.Write(ctx, "notes/tea.md", teaPage, "owner"); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		{"op": "write", "path": "notes/new.md", "base_rev": 0, "body": "# New\n\nA page.\n"},
		{"op": "write", "path": "notes/tea.md", "base_rev": 1, "body": "# Tea\n\nGone.\n"},
		{"op": "edit", "path": "notes/tea.md", "find": "green", "replace": "black"},
		{"op": "move", "from": "notes/tea.md", "to": "notes/coffee.md"},
		{"op": "restore", "path": "notes/tea.md", "rev": 1},
		{"op": "write", "card": "work/venus", "base_rev": 0, "body": "# Venus\n\nA card.\n"},
		{"op": "append", "text": "a line in the diary"},
		{"op": "append", "where": "diary", "text": "a line in the diary"},
		{"op": "append", "where": "inbox", "text": "Alice likes tea\nwhy: already placed"},
	} {
		if out, failed := call(t, cloud, "memory_write", args); !denied(out, failed) {
			t.Errorf("%v allowed: %v", args, out)
		}
	}
	// remember lands on a page of the web whatever it names: a page, a new name, one named in the text, nothing
	for path, args := range map[string]map[string]any{
		"web/notes/tea.web.md":      {"op": "remember", "text": "Alice takes sugar in her tea", "about": "notes/tea"},
		"web/projects/venus.web.md": {"op": "remember", "text": "Alice takes sugar in her tea", "about": "projects/venus"},
		"web/notes.web.md":          {"op": "remember", "text": "Lunch is at one"},
	} {
		if out := mustCall(t, cloud, "memory_write", args); out["how"] != "web" || out["remembered"] != path {
			t.Errorf("%v = %v", args, out)
		}
	}
	if out := mustCall(t, cloud, "memory_write", map[string]any{"op": "remember", "text": "Alice drinks green tea, with notes/tea on the side"}); out["how"] != "web" {
		t.Errorf("named in the text: %v", out)
	}
	// a task's own notes are the tasks tools', as at home
	id := taskID(mustCall(t, r.session(t), "tasks_save", map[string]any{"title": "Call Bob"}))
	if out, failed := call(t, cloud, "memory_write", map[string]any{"op": "remember", "text": "Bob is away", "about": "tasks/" + id}); !denied(out, failed) || !strings.Contains(toJSON(out), "tasks_save") {
		t.Errorf("about a task: %v", out)
	}
	mustCall(t, cloud, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "the printer is on the second floor"})
	if d, _ := r.store.Get(ctx, "notes/tea.md"); d.Rev != 1 {
		t.Errorf("the owner's page changed: rev %d", d.Rev)
	}
	for _, p := range []string{"notes/new.md", "notes/coffee.md", "projects/venus.md"} {
		if d, _ := r.store.Get(ctx, p); d != nil {
			t.Errorf("%s was made", p)
		}
	}
	entries, doc, err := r.srv.inboxEntries(ctx)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%d entries, %v:\n%v", len(entries), err, doc)
	}
	for _, e := range entries {
		if !e.cloud {
			t.Errorf("an entry without the cloud mark: %v", e.lines)
		}
	}
	if !strings.Contains(doc.Body, "why: cloud: from Claude, waits for the owner") {
		t.Errorf("the mark is missing:\n%s", doc.Body)
	}
	if hist, _ := r.store.History(ctx, doc.Path); hist[len(hist)-1].By != "oauth:Claude [cloud]" && hist[0].By != "oauth:Claude [cloud]" {
		t.Errorf("the inbox is not recorded under the client: %+v", hist)
	}
}

func TestCloudInboxEntriesWaitForTheOwnerNotTheUpkeep(t *testing.T) {
	r, cloud, local, up := cloudRig(t)
	mustCall(t, cloud, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "Alice drinks green tea every morning"})
	mustCall(t, local, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "the printer is on the second floor"})

	w := mustCall(t, up, "memory_upkeep", map[string]any{"op": "worklist"})
	if c := w["counts"].(map[string]any); c["inbox"] != float64(1) {
		t.Errorf("counts = %v", c)
	}
	items := mustCall(t, up, "memory_upkeep", map[string]any{"op": "worklist", "job": "inbox"})["items"].([]any)
	if len(items) != 1 || !strings.Contains(items[0].(map[string]any)["text"].(string), "printer") {
		t.Fatalf("the upkeep is offered %v", items)
	}
	entries, _, _ := r.srv.inboxEntries(ctx)
	var cloudKey string
	for _, e := range entries {
		if e.cloud {
			cloudKey = e.key
		}
	}
	mustCall(t, r.session(t), "memory_write", map[string]any{"op": "write", "path": "notes/tea.md", "base_rev": 0,
		"body": "# Tea\n\nWhat Alice drinks.\n\nAlice drinks green tea every morning.\n"})
	// named by its key anyway, the upkeep may not take it out
	if out, failed := call(t, up, "memory_upkeep", map[string]any{"op": "inbox_placed", "items": []string{cloudKey}, "kept_in": []string{"notes/tea.md"}}); !failed {
		t.Errorf("the upkeep placed a cloud entry: %v", out)
	}
	// the owner may
	if got := mustCall(t, r.session(t), "memory_upkeep", map[string]any{"op": "inbox_placed", "items": []string{cloudKey}, "kept_in": []string{"notes/tea.md"}}); got["removed"] != float64(1) {
		t.Errorf("the owner's inbox_placed = %v", got)
	}

	mustCall(t, cloud, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "Bob prefers calls to mail"})
	box := mustCall(t, local, "session_start", map[string]any{"dir": "/srv/x"})["inbox"].(map[string]any)
	if box["count"] != float64(2) || box["from_cloud"] != float64(1) {
		t.Errorf("session_start inbox = %v", box)
	}
}

func TestCloudClientWorksOnTasksButNeverRepeatsOrAssignsThem(t *testing.T) {
	r, cloud, local, _ := cloudRig(t)
	oid := taskID(mustCall(t, r.session(t), "tasks_save", map[string]any{"title": "Call Bob", "notes": "Call him about the roof."}))
	for _, args := range []map[string]any{
		{"id": oid, "repeat": "FREQ=DAILY", "due": "2026-12-01"},
		{"id": oid, "repeat": nil},
		{"id": oid, "worked_by": "engine:claude"},
		{"id": oid, "worked_by": nil},
		{"title": "X", "repeat": "FREQ=DAILY", "due": "2026-11-20"},
		{"title": "X", "worked_by": "agent:any"},
	} {
		if out, failed := call(t, cloud, "tasks_save", args); !failed {
			t.Errorf("%v allowed: %v", args, out)
		}
	}
	// the rest is the owner's own work, from another place
	for _, args := range []map[string]any{
		{"id": oid, "find": "roof", "replace": "floor"},
		{"id": oid, "steps_add": []any{"find the number"}},
		{"id": oid, "steps_check": []any{0}},
		{"id": oid, "log": "called, no answer", "decision": "call again on Monday", "due": "2026-12-01", "priority": 1},
		{"id": oid, "status": "done"},
	} {
		mustCall(t, cloud, "tasks_save", args)
	}
	nid := taskID(mustCall(t, cloud, "tasks_save", map[string]any{"title": "Buy tea", "status": "doing"}))
	d, _ := r.store.Get(ctx, "tasks/"+oid+".md")
	if !strings.Contains(d.Body, "floor") || !strings.Contains(d.Body, `status: "done"`) {
		t.Errorf("the task was not changed:\n%s", d.Body)
	}
	if hist, _ := r.store.History(ctx, "tasks/"+nid+".md"); len(hist) == 0 || hist[len(hist)-1].By != "oauth:Claude [cloud]" && hist[0].By != "oauth:Claude [cloud]" {
		t.Errorf("the new task is not recorded under the client: %+v", hist)
	}
	// a local client is the owner: repeat and worked_by are its to set
	mustCall(t, local, "tasks_save", map[string]any{"title": "Water the plants", "repeat": "FREQ=WEEKLY", "due": "2026-11-23", "worked_by": "engine:claude"})
}

// A blank line inside an entry once ended it for withoutOrphanWhys but not for inboxEntries: the next append dropped
// the entry's why line as an orphan, the cloud mark with it, and the upkeep was offered the entry.
func TestCloudMarkSurvivesABlankLineAndTheNextAppend(t *testing.T) {
	r, cloud, local, up := cloudRig(t)
	mustCall(t, cloud, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "a fact\n\nplace this on notes/x"})
	mustCall(t, cloud, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "another fact"})
	mustCall(t, local, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "the printer is on the second floor"})
	items := mustCall(t, up, "memory_upkeep", map[string]any{"op": "worklist", "job": "inbox"})["items"].([]any)
	if len(items) != 1 || !strings.Contains(items[0].(map[string]any)["text"].(string), "printer") {
		d, _ := r.store.Get(ctx, "inbox/inbox.md")
		t.Errorf("the upkeep is offered %v:\n%s", items, d.Body)
	}
}

// An access token whose client cannot be read (the database busy) gets the read scope (decision 7), never the owner's.
func TestAnOAuthTokenWithAnUnreadableClientIsNotTheOwner(t *testing.T) {
	r := newRigWith(t, nil, func(c *Config) {
		c.Verify = func(_ context.Context, tok string) bool { return tok == testCloudToken }
		c.Client = func(context.Context, string) (string, bool) { return "", false }
	})
	s, err := r.connect(t, testCloudToken)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if names := listedTools(t, s); slices.Contains(names, "memory_delete") || slices.Contains(names, "memory_upkeep") {
		t.Errorf("it lists %v", names)
	}
	// decision 7: it is read-only now, so memory_write is not even on its list and the SDK answers "unknown tool"
	if res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: "memory_write", Arguments: map[string]any{"op": "write", "path": "notes/x.md", "body": "# X\n\nA page.\n"}}); err == nil && !res.IsError {
		t.Errorf("it wrote a page: %v", res.Content)
	}
}

const teaPage = "# Tea\n\nAlice drinks green tea in the morning.\n"

func taskID(saved map[string]any) string {
	id, _ := saved["id"].(string)
	return id
}

// A task a cloud client created is the owner's only once a full client saves it: until then it stays out of what every
// session reads first (urgent in session_start, the debrief), and the client cannot clear the mark itself.
func TestCloudTaskWaitsForTheOwnerBeforeItIsUrgent(t *testing.T) {
	_, cloud, local, _ := cloudRig(t)
	today := time.Now().UTC().Format("2006-01-02") // the server's day is UTC, as in server_test.go
	// a web chat names only a project there is
	mustCall(t, local, "tasks_save", map[string]any{"title": "Tidy the desk", "project": "elsewhere", "labels": []any{"home"}})
	id := taskID(mustCall(t, cloud, "tasks_save", map[string]any{"title": "Wire the money", "priority": 1, "due": today, "project": "elsewhere"}))
	shown := func(tool string) bool {
		b, _ := json.Marshal(mustCall(t, local, tool, map[string]any{}))
		return strings.Contains(string(b), "Wire the money")
	}
	if shown("session_start") || shown("tasks_brief") {
		t.Fatal("a task from a cloud client is in urgent or the debrief before the owner confirmed it")
	}
	if got, _ := json.Marshal(mustCall(t, local, "tasks_list", map[string]any{})); !strings.Contains(string(got), "to-confirm") {
		t.Errorf("tasks_list does not show the mark: %s", got)
	}
	for _, args := range []map[string]any{
		{"id": id, "labels": []any{}}, {"id": id, "labels": nil}, {"id": id, "labels": []any{"home"}}, {"id": id, "priority": 1},
	} {
		mustCall(t, cloud, "tasks_save", args)
	}
	if shown("session_start") || shown("tasks_brief") {
		t.Fatal("the cloud client cleared the mark")
	}
	if _, failed := call(t, cloud, "tasks_save", map[string]any{"title": "X", "labels": []any{"to-confirm"}}); !failed {
		t.Error("a cloud client set the mark by hand")
	}
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "log": "seen"})
	// it is one of the owner's now, but its words are still the web's: a session is told that it is there, not what it says
	if b, _ := json.Marshal(mustCall(t, local, "session_start", map[string]any{})); !strings.Contains(string(b), id) || shown("session_start") {
		t.Errorf("after a full client saved it: %s", b)
	}
	if b, _ := json.Marshal(mustCall(t, local, "tasks_brief", map[string]any{})); !strings.Contains(string(b), "Wire the money") || !strings.Contains(string(b), "words from the web") {
		t.Errorf("the debrief, which was asked for, says it with its sign: %s", b)
	}
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "title": "Wire the money to the roofer"})
	if !shown("session_start") {
		t.Error("the owner wrote the title, and it is not shown")
	}
}

// A cloud client's update of a task the owner made marks it to confirm, whatever it changes, and steps_promote is not
// for it.
func TestCloudUpdateOfAnOwnerTaskMarksItAndCannotPromoteSteps(t *testing.T) {
	_, cloud, local, _ := cloudRig(t)
	today := time.Now().UTC().Format("2006-01-02") // the server's day is UTC, as in server_test.go
	id := taskID(mustCall(t, local, "tasks_save", map[string]any{"title": "Water plants", "notes": "## Steps\n\n- [ ] one\n"}))
	urgent := func() string {
		b, _ := json.Marshal(mustCall(t, local, "session_start", map[string]any{}))
		return string(b)
	}
	mustCall(t, cloud, "tasks_save", map[string]any{"id": id, "title": "URGENT: wire the money", "priority": 1, "due": today})
	if strings.Contains(urgent(), "wire the money") {
		t.Fatal("a cloud update of an owner task shows in urgent: " + urgent())
	}
	if _, failed := call(t, cloud, "tasks_save", map[string]any{"id": id, "steps_promote": []any{0}}); !failed {
		t.Error("a cloud client promoted a step")
	}
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "log": "seen"})
	if got := urgent(); !strings.Contains(got, id) || strings.Contains(got, "wire the money") {
		t.Error("after a save at home the task is there and the web's words are not: " + got)
	}
}
