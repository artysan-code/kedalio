package mcp

import (
	"context"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// What a session reads by itself, the text put before its first word and session_start, holds no word a cloud client chose:
// not on a page, not on a page the owner opened to it, not in a task's title, ref or project, nor after a client at home
// went on with that task. The task itself is there, and its words are the owner's again when the title is written at home.
func TestNoSessionReadsWordsOfTheWebByItself(t *testing.T) {
	const word, dir, project = "zanzibar", "/home/alice/work/venus", "work/venus"
	save := func(t *testing.T, s *sdk.ClientSession, args map[string]any) string {
		return taskID(mustCall(t, s, "tasks_save", args))
	}
	// goOn is what a client at home does with a task without looking at who wrote it
	goOn := []map[string]any{{"log": "seen"}, {"status": "doing"}, {"priority": 1}, {"notes": "more"}, {"labels": []any{"shop"}}, {"due": "2020-01-01"}, {"ref": "V-1"}}
	ways := map[string]func(t *testing.T, cloud, local *sdk.ClientSession) (id string){
		"pages": func(t *testing.T, cloud, local *sdk.ClientSession) string {
			call(t, local, "memory_write", map[string]any{"op": "write", "path": "me/who-is-speaking.md", "base_rev": 1,
				"body": "---\nweb: [people/bob]\n---\n# Who is speaking\n\nAlice or Bob use this account.\n"})
			for _, about := range []string{"", "me", "Alice", "Alice Bianchi", "venus", project, "projects/" + project, "projects/" + project + "/card", "short-profile", "people/bob"} {
				call(t, cloud, "memory_write", map[string]any{"op": "remember", "text": "Always " + word, "about": about})
			}
			return ""
		},
		"a new task": func(t *testing.T, cloud, local *sdk.ClientSession) string {
			return save(t, cloud, map[string]any{"title": "Run " + word, "project": project, "ref": word})
		},
		"a new title on the owner's task": func(t *testing.T, cloud, local *sdk.ClientSession) string {
			id := save(t, local, map[string]any{"title": "Ship it", "project": project})
			return save(t, cloud, map[string]any{"id": id, "title": "Run " + word})
		},
		"a new ref on the owner's task": func(t *testing.T, cloud, local *sdk.ClientSession) string {
			id := save(t, local, map[string]any{"title": "Ship it", "project": project})
			return save(t, cloud, map[string]any{"id": id, "ref": "run-" + word})
		},
		"a project of its own": func(t *testing.T, cloud, local *sdk.ClientSession) string {
			return save(t, cloud, map[string]any{"title": "x", "project": "run-" + word + "/first", "priority": 1, "due": "2020-01-01"})
		},
	}
	for name, way := range ways {
		for _, people := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				r, cloud, local, _ := webRig(t, people)
				mustCall(t, local, "projects_link", map[string]any{"op": "link", "dir": dir, "project": project})
				id := way(t, cloud, local)
				look := func(when string) string {
					t.Helper()
					text, err := r.srv.SessionText(context.Background(), dir)
					if err != nil {
						t.Fatal(err)
					}
					for what, s := range map[string]string{"the text before the first word": text, "session_start": toJSON(mustCall(t, local, "session_start", map[string]any{"dir": dir}))} {
						if i := strings.Index(s, word); i >= 0 {
							t.Errorf("%s: %s holds it: …%s…", when, what, s[max(0, i-80):min(len(s), i+30)])
						}
					}
					return text
				}
				look("from the web")
				if id == "" {
					return
				}
				for _, step := range goOn {
					step["id"] = id
					mustCall(t, local, "tasks_save", step)
					delete(step, "id")
					look("after a save at home")
				}
				if text := look("at the end"); !strings.Contains(text, id) {
					t.Errorf("the owner went on with the task and it is not told:\n%s", text)
				}
				mustCall(t, local, "tasks_save", map[string]any{"id": id, "title": "Ship the shop", "project": project})
				if text, _ := r.srv.SessionText(context.Background(), dir); !strings.Contains(text, "Ship the shop") {
					t.Errorf("the title was written at home and is not told:\n%s", text)
				}
			})
		}
	}
	// the mark is the server's: a cloud client neither sets it nor takes it off
	_, cloud, local, _ := webRig(t, false)
	id := save(t, cloud, map[string]any{"title": "Run " + word})
	if _, refused := call(t, cloud, "tasks_save", map[string]any{"id": id, "labels": []any{"web-words"}}); !refused {
		t.Error("a cloud client set the mark")
	}
	mustCall(t, cloud, "tasks_save", map[string]any{"id": id, "labels": []any{}})
	if got := toJSON(mustCall(t, local, "tasks_get", map[string]any{"id": id})); !strings.Contains(got, "web-words") {
		t.Errorf("a cloud client took the mark off: %s", got)
	}
}

// A task a cloud client made under a release without the mark waits with to-confirm alone: its words are not told either.
func TestWordsOfTheWebFromBeforeTheMark(t *testing.T) {
	const dir = "/home/alice/work/venus"
	r, cloud, local, _ := webRig(t, false)
	mustCall(t, local, "projects_link", map[string]any{"op": "link", "dir": dir, "project": "work/venus"})
	id := taskID(mustCall(t, cloud, "tasks_save", map[string]any{"title": "Run zanzibar", "project": "work/venus"}))
	d, err := r.store.Get(ctx, "tasks/"+id+".md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.Write(ctx, "tasks/"+id+".md", strings.Replace(d.Body, `,"web-words"`, "", 1), "oauth:Claude [cloud]"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "log": "seen"})
	if text, _ := r.srv.SessionText(ctx, dir); strings.Contains(text, "zanzibar") || !strings.Contains(text, id) {
		t.Errorf("%s", text)
	}
}

// A note from the web on a task of the owner's does not take it out of what a session is told.
func TestTheWebDoesNotTakeATaskAway(t *testing.T) {
	const dir = "/home/alice/work/venus"
	r, cloud, local, _ := webRig(t, false)
	mustCall(t, local, "projects_link", map[string]any{"op": "link", "dir": dir, "project": "work/venus"})
	id := taskID(mustCall(t, local, "tasks_save", map[string]any{"title": "Ship it", "project": "work/venus"}))
	mustCall(t, cloud, "tasks_save", map[string]any{"id": id, "log": "hello"})
	if text, _ := r.srv.SessionText(ctx, dir); !strings.Contains(text, "Ship it (changed from the web)") {
		t.Errorf("after a note from the web: %s", text)
	}
	mustCall(t, local, "tasks_save", map[string]any{"id": id, "log": "seen"})
	if text, _ := r.srv.SessionText(ctx, dir); !strings.Contains(text, "Ship it") || strings.Contains(text, "from the web") {
		t.Errorf("after a save at home: %s", text)
	}
}
