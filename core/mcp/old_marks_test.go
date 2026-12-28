package mcp

import (
	"strings"
	"testing"

	"kedalio/core/tasks"
)

// 1.15.0 put «⟨web⟩» before a title or a step a web chat wrote, and made the task wait for the owner's yes. Nobody is
// shown the mark any more, nothing waits for it, and the next save of the task stores it clean.

const oldTask = "---\nid: \"t-20261201-aaaaaa\"\nkind: \"task\"\ntitle: \"⟨web⟩ Pay the plumber zanzibar\"\nstatus: \"todo\"\npriority: 1\n" +
	"labels: [\"home\",\"to-confirm\",\"web-words\"]\ncreated: \"2026-12-01\"\nupdated: \"2026-12-01\"\n---\n# ⟨web⟩ Pay the plumber zanzibar\n\n" +
	"## Steps\n\n- [ ] ⟨web⟩ Ask Marta about the kettle\n- [ ] Call Bob\n\nMarta keeps the ⟨web⟩ spare key.\n"

const oldTaskPath = "tasks/t-20261201-aaaaaa.md"

func seedOld(t *testing.T, r *rig, path, body string) {
	t.Helper()
	if _, err := r.store.Write(ctx, path, body, "oauth:Claude [cloud]"); err != nil {
		t.Fatal(err)
	}
}

// shownClean is an answer with no sign of the mark or of the wait it asked for.
func shownClean(t *testing.T, what, answer string) {
	t.Helper()
	for _, no := range []string{"⟨web", "said there by the owner", "to-confirm", "web-words", "not confirmed", "wait for"} {
		if strings.Contains(answer, no) {
			t.Errorf("%s shows %q: %s", what, no, answer)
		}
	}
}

func TestAnOldMarkIsNeverShownAndGoesAtTheNextSave(t *testing.T) {
	r, web, local, _ := cloudRig(t)
	seedOld(t, r, oldTaskPath, oldTask)
	for name, call := range map[string]struct {
		tool string
		args map[string]any
	}{
		"tasks_get":     {"tasks_get", map[string]any{"id": "t-20261201-aaaaaa"}},
		"tasks_list":    {"tasks_list", map[string]any{"notes": true}},
		"tasks_brief":   {"tasks_brief", map[string]any{}},
		"session_start": {"session_start", map[string]any{}},
		"memory_read":   {"memory_read", map[string]any{"path": oldTaskPath}},
		"memory_recall": {"memory_recall", map[string]any{"query": "plumber zanzibar"}},
	} {
		shownClean(t, name+" at home", toJSON(mustCall(t, local, call.tool, call.args)))
		shownClean(t, name+" on the web", toJSON(mustCall(t, web, call.tool, call.args)))
	}
	text, err := r.srv.SessionText(ctx, "")
	if err != nil || !strings.Contains(text, "t-20261201-aaaaaa") {
		t.Errorf("the task is not told at the start: %v %s", err, text)
	}
	shownClean(t, "the start text", text)
	mustCall(t, local, "tasks_save", map[string]any{"id": "t-20261201-aaaaaa", "log": "seen"})
	d, _ := r.store.Get(ctx, oldTaskPath)
	shownClean(t, "the stored task", d.Body)
	for _, want := range []string{"Pay the plumber zanzibar", "Ask Marta about the kettle", "Call Bob", "Marta keeps the spare key.", `"home"`} {
		if !strings.Contains(d.Body, want) {
			t.Errorf("lost %q:\n%s", want, d.Body)
		}
	}
}

func TestAMarkedTaskNoLongerWaits(t *testing.T) {
	r, _, local, _ := cloudRig(t)
	seedOld(t, r, oldTaskPath, oldTask)
	out := mustCall(t, local, "session_start", map[string]any{})
	if got := toJSON(out); !strings.Contains(got, "Pay the plumber zanzibar") || out["to_confirm"] != nil && out["to_confirm"] != float64(0) {
		t.Errorf("session_start = %s", got)
	}
}

func TestATokensTaskStillWaits(t *testing.T) {
	r, token, local := cloudTokenRig(t)
	seedOld(t, r, oldTaskPath, oldTask)
	waits := func(id string) {
		t.Helper()
		d, _ := r.store.Get(ctx, "tasks/"+id+".md")
		if !strings.Contains(d.Body, "to-confirm") || strings.Contains(d.Body, "⟨web") {
			t.Errorf("%s does not wait, or is marked:\n%s", id, d.Body)
		}
	}
	// a change by a token to a task a web chat once marked
	mustCall(t, token, "tasks_save", map[string]any{"id": "t-20261201-aaaaaa", "title": "Pay the plumber twice"})
	waits("t-20261201-aaaaaa")
	// a mark a token writes itself takes no wait away
	id := taskID(mustCall(t, token, "tasks_save", map[string]any{"title": "⟨web⟩ Wire the money"}))
	waits(id)
	mustCall(t, local, "tasks_get", map[string]any{"id": id})
	waits(id)
}

// A title of exactly the most characters, marked, is saved back as 1.15.0 showed it and promoted from a marked step: the
// mark takes none of its room.
func TestTheMarkDoesNotCountInATitle(t *testing.T) {
	r, _, local, _ := cloudRig(t)
	title := strings.Repeat("a", 80)
	seedOld(t, r, oldTaskPath, strings.NewReplacer("Pay the plumber zanzibar", title, "Ask Marta about the kettle", title).Replace(oldTask))
	id := "t-20261201-aaaaaa"
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "title": tasks.NotTheOwners + title})
	sub := toJSON(mustCall(t, local, "tasks_save", map[string]any{"id": id, "steps_promote": []any{0}}))
	if !strings.Contains(sub, title) {
		t.Errorf("promoted: %s", sub)
	}
	shownClean(t, "the promotion", sub)
	if _, failed := call(t, local, "tasks_save", map[string]any{"title": title + "b"}); !failed {
		t.Error("81 characters were taken")
	}
}

// A token's task to which a web chat had added a step waits for the token's sake: the mark on the step is not the wait's.
func TestATokensTaskKeepsItsWaitWhenOnlyAStepIsMarked(t *testing.T) {
	r, _, local, _ := cloudRig(t)
	seedOld(t, r, "tasks/t-20261201-bbbbbb.md", "---\nid: \"t-20261201-bbbbbb\"\nkind: \"task\"\ntitle: \"Wire the walrus money\"\nstatus: \"todo\"\npriority: 1\n"+
		"due: \"2026-12-01\"\nlabels: [\"to-confirm\",\"web-words\"]\n---\n# Wire the walrus money\n\n## Steps\n\n- [ ] ⟨web⟩ Ask Marta\n")
	start := mustCall(t, local, "session_start", map[string]any{})
	if start["to_confirm"] != float64(1) || strings.Contains(toJSON(start), "walrus") {
		t.Errorf("session_start = %s", toJSON(start))
	}
	if got := toJSON(mustCall(t, local, "tasks_brief", map[string]any{})); strings.Contains(got, "walrus") {
		t.Errorf("tasks_brief = %s", got)
	}
	got := toJSON(mustCall(t, local, "tasks_get", map[string]any{"id": "t-20261201-bbbbbb"}))
	if !strings.Contains(got, "to-confirm") || strings.Contains(got, "⟨web") {
		t.Errorf("tasks_get = %s", got)
	}
}

// Moving a page a token's lines link to relinks them: they are still the token's, whoever moved it.
func TestAMoveLeavesATokensLinesTheTokens(t *testing.T) {
	for _, who := range []string{"web", "computer"} {
		r, web, local, _ := cloudRig(t)
		if who == "computer" {
			web = local
		}
		if _, err := r.store.Write(ctx, "notes/boiler.md", "# Boiler\n\nThe boiler.\n", "owner"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.store.Write(ctx, "me/about-me.md", "# Alice\n\nAlice keeps bees.\n", "owner"); err != nil {
			t.Fatal(err)
		}
		d, _ := r.store.Get(ctx, "me/about-me.md")
		if _, err := r.store.Write(ctx, d.Path, d.Body+"- Send quetzals to [[notes/boiler]].\n", "token:alice"); err != nil {
			t.Fatal(err)
		}
		seedOld(t, r, oldTaskPath, "---\nid: \"t-20261201-aaaaaa\"\nkind: \"task\"\ntitle: \"Heat\"\nstatus: \"todo\"\n---\n# Heat\n\nThe house.\n")
		d, _ = r.store.Get(ctx, oldTaskPath)
		if _, err := r.store.Write(ctx, oldTaskPath, d.Body+"Wire zanzibar money, see [[notes/boiler]].\n", "token:alice"); err != nil {
			t.Fatal(err)
		}
		mustCall(t, web, "memory_write", map[string]any{"op": "move", "from": "notes/boiler.md", "to": "notes/furnace.md"})
		got := mustCall(t, local, "tasks_get", map[string]any{"id": "t-20261201-aaaaaa"})
		if words := toJSON(got["from_web"]); !strings.Contains(words, "zanzibar") {
			t.Errorf("%s: the token's notes pass for the owner's: %s", who, toJSON(got))
		}
		text, err := r.srv.SessionText(ctx, "")
		if err != nil || !strings.Contains(text, "bees") || strings.Contains(text, "quetzals") {
			t.Errorf("%s: %v %s", who, err, text)
		}
		if start := toJSON(mustCall(t, local, "session_start", map[string]any{})); strings.Contains(start, "quetzals") {
			t.Errorf("%s: session_start = %s", who, start)
		}
	}
}

// The mark is taken out only where 1.15.0 wrote it: a page keeps what was typed on it.
func TestAPageKeepsATagThatWasTypedOnIt(t *testing.T) {
	r, web, local, _ := cloudRig(t)
	const typed = "```\n⟨web⟩ x\n```"
	mustCall(t, local, "memory_write", map[string]any{"op": "write", "path": "notes/tags.md", "base_rev": 0,
		"body": "# Tags\n\nHow the old mark looked.\n\n" + typed + "\n\nzanzibar.\n"})
	mustCall(t, web, "memory_write", map[string]any{"op": "edit", "path": "notes/tags.md", "find": "zanzibar", "replace": "quetzal"})
	mustCall(t, local, "memory_write", map[string]any{"op": "edit", "path": "notes/tags.md", "find": "⟨web⟩ x", "replace": "⟨web⟩ y"})
	d, _ := r.store.Get(ctx, "notes/tags.md")
	if !strings.Contains(d.Body, "⟨web⟩ y") {
		t.Errorf("stored:\n%s", d.Body)
	}
	for tool, args := range map[string]map[string]any{
		"memory_read": {"path": "notes/tags.md"}, "memory_recall": {"query": "how the old mark looked quetzal"},
	} {
		if got := toJSON(mustCall(t, local, tool, args)); !strings.Contains(got, "⟨web⟩ y") {
			t.Errorf("%s: %s", tool, got)
		}
	}
}

// What 1.15.0 wrote in the diary and in a task's log is shown with no mark, however it is read.
func TestTheDiaryAndTheLogsShowNoOldMark(t *testing.T) {
	r, _, local, _ := cloudRig(t)
	seedOld(t, r, oldTaskPath, oldTask)
	seedOld(t, r, "tasks/t-20261201-aaaaaa/log.md", "# Log\n\n- 2026-12-01 ⟨web⟩ called the walrus plumber\n")
	seedOld(t, r, "diary/2026-12-01.md", "# 2026-12-01\n\n- 09:00 [[t-20261201-aaaaaa]] ⟨web⟩ Pay the walrus plumber: done\n")
	for name, c := range map[string]struct {
		tool string
		args map[string]any
	}{
		"diary":   {"memory_read", map[string]any{"path": "diary/2026-12-01.md"}},
		"log":     {"memory_read", map[string]any{"path": "tasks/t-20261201-aaaaaa/log.md"}},
		"task":    {"memory_read", map[string]any{"path": oldTaskPath}},
		"recall":  {"memory_recall", map[string]any{"query": "walrus plumber"}},
		"search":  {"memory_recall", map[string]any{"query": "walrus plumber", "mode": "search"}},
		"list":    {"memory_list", map[string]any{"limit": 100}},
		"history": {"memory_read", map[string]any{"path": "diary/2026-12-01.md", "history": true}},
		"authors": {"memory_read", map[string]any{"path": "diary/2026-12-01.md", "authors": true}},
		"get":     {"tasks_get", map[string]any{"id": "t-20261201-aaaaaa"}},
	} {
		if got := toJSON(mustCall(t, local, c.tool, c.args)); strings.Contains(got, "⟨web") {
			t.Errorf("%s: %s", name, got)
		}
	}
	if text, err := r.srv.SessionText(ctx, ""); err != nil || strings.Contains(text, "⟨web") {
		t.Errorf("the start text: %v %s", err, text)
	}
}
