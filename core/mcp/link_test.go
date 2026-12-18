package mcp

import (
	"strings"
	"testing"
)

func refusedText(t *testing.T, out map[string]any) string {
	t.Helper()
	return strings.ToLower(wordsOf(out))
}

func wordsOf(m map[string]any) string {
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				b.WriteString(k + " ")
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case string:
			b.WriteString(x + " ")
		}
	}
	walk(m)
	return b.String()
}

func TestProjectsLinkNestedFolderIsAllowedAndClearsIgnore(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "ignore", "dir": "/h/work/a/sub"})
	got := mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a/sub", "name": "work/a/sub"})
	if got["project"] != "work/a/sub" {
		t.Fatalf("nested %v", got)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a/sub"}); st["folder"] != "known" {
		t.Errorf("the link did not clear the ignore: %v", st["folder"])
	}
	// a folder that is another project's exact place is still refused
	if out, failed := call(t, s, "projects_link", map[string]any{"op": "link", "dir": "/h/work/a/sub", "project": "work/a"}); !failed ||
		!strings.Contains(refusedText(t, out), "op=move") {
		t.Errorf("link onto another project's place: %v", out)
	}
}

func TestProjectsLinkCreateBareNameUnderARootProposesThePath(t *testing.T) {
	s := newOpsRig(t).session(t)
	out, failed := call(t, s, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/personal/projects/x", "name": "x"})
	if !failed || !strings.Contains(refusedText(t, out), "name=personal/projects/x") {
		t.Fatalf("bare name: %v", out)
	}
	if got := mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/srv/x", "name": "x"}); got["project"] != "x" {
		t.Errorf("outside the roots it is allowed: %v", got)
	}
}

func TestProjectsLinkIgnoreOnAPlaceIsRefusedUntilDetached(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	if out, failed := call(t, s, "projects_link", map[string]any{"op": "ignore", "dir": "/h/work/a"}); !failed ||
		!strings.Contains(refusedText(t, out), "op=detach") {
		t.Fatalf("ignore on a place: %v", out)
	}
	det := mustCall(t, s, "projects_link", map[string]any{"op": "detach", "dir": "/h/work/a"})
	list := det["detached"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["project"] != "work/a" || list[0].(map[string]any)["kind"] != "folder" {
		t.Fatalf("detached %v", det)
	}
	mustCall(t, s, "projects_link", map[string]any{"op": "ignore", "dir": "/h/work/a"})
	if _, failed := call(t, s, "projects_link", map[string]any{"op": "detach", "dir": "/h/work/a"}); !failed {
		t.Error("detach of what is no place")
	}
	if _, failed := call(t, s, "projects_link", map[string]any{"op": "detach"}); !failed {
		t.Error("detach with nothing named")
	}
}

func TestProjectsLinkMovePlaceToAnotherProject(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a", "repo": "https://git.example.com/x/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/b", "name": "work/b"})
	got := mustCall(t, s, "projects_link", map[string]any{"op": "move", "dir": "/h/work/a", "repo": "git@git.example.com:x/a.git", "project": "work/b"})
	moved := got["moved"].([]any)
	if got["project"] != "work/b" || got["from"] != "work/a" || len(moved) != 2 || moved[0].(map[string]any)["kind"] == nil {
		t.Fatalf("move %v", got)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"}); st["project"] != "work/b" {
		t.Errorf("session_start %v", st)
	}
	for name, args := range map[string]map[string]any{
		"a place that is none":   {"op": "move", "dir": "/h/work/zzz", "project": "work/b"},
		"a project that is not":  {"op": "move", "dir": "/h/work/a", "project": "work/nope"},
		"no destination":         {"op": "move", "dir": "/h/work/a"},
		"nothing to move":        {"op": "move", "project": "work/b"},
		"a folder under a place": {"op": "move", "dir": "/h/work/a/sub", "project": "work/b"},
		"a bad destination path": {"op": "move", "dir": "/h/work/a", "project": "Not A Path"},
	} {
		if out, failed := call(t, s, "projects_link", args); !failed {
			t.Errorf("%s: %v", name, out)
		}
	}
}

func TestProjectsLinkMoveClearsTheFolderIgnore(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/b", "name": "work/b"})
	// an ignore written behind the tool's back, as an older version could
	if err := r.srv.cfg.Ops.Projects.Ignore(ctx, "/h/work/a"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "projects_link", map[string]any{"op": "move", "dir": "/h/work/a", "project": "work/b"})
	if ok, _ := r.srv.cfg.Ops.Projects.Ignored(ctx, "/h/work/a"); ok {
		t.Error("the ignore is still there")
	}
}

func TestProjectsLinkRenameMovesPlacesSettingsTasksAndPages(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/old", "name": "work/old", "repo": "https://git.example.com/x/old"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/old/sub", "name": "work/old/sub"})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/old.session", "value": map[string]any{"mode": "work"}})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/old", "body": "# work/old\n\nThe old one.\n", "base_rev": 0})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/old/sub", "body": "# work/old/sub\n\nThe sub.\n", "base_rev": 0})
	t1 := mustCall(t, s, "tasks_save", map[string]any{"title": "Pay the invoice", "project": "work/old"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Sub task", "project": "work/old/sub"})

	got := mustCall(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/old", "name": "work/new"})
	if got["project"] != "work/new" || got["from"] != "work/old" || got["places"] != 2.0 || got["settings"] != 1.0 ||
		got["tasks"] != 1.0 || got["pages"] != 1.0 || got["not_moved"] != nil {
		t.Fatalf("rename %v", got)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/old"}); st["project"] != "work/new" || st["card"] == nil {
		t.Errorf("session_start %v", st)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/old/sub"}); st["project"] != "work/old/sub" {
		t.Errorf("a sub-project keeps its path: %v", st)
	}
	if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/new.session"}); b["origin"] != "own" {
		t.Errorf("setting %v", b)
	}
	moved := mustCall(t, s, "tasks_get", map[string]any{"id": t1["id"]})
	if moved["task"].(map[string]any)["project"] != "work/new" || !strings.Contains(wordsOf(moved), "project renamed from work/old") {
		t.Errorf("task %v", moved)
	}
	if left := mustCall(t, s, "tasks_list", map[string]any{"project": "work/old"}); left["count"] != 1.0 {
		t.Errorf("only the sub-project's task stays: %v", left)
	}
	if sub := mustCall(t, s, "memory_read", map[string]any{"path": "projects/work/old/sub/card.md"}); sub["body"] == nil {
		t.Errorf("sub card %v", sub)
	}

	// again, with nothing left at the old path: a refusal that names it
	if out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/old", "name": "work/new"}); !failed ||
		!strings.Contains(refusedText(t, out), "no project work/old") {
		t.Errorf("again: %v", out)
	}
}

func TestProjectsLinkRenameCompletesWhatIsMissing(t *testing.T) {
	r := newOpsRig(t)
	s := r.session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/old", "name": "work/old"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/old", "body": "# work/old\n\nThe old one.\n", "base_rev": 0})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Pay the invoice", "project": "work/old"})
	// the places went in an earlier call that stopped after them
	if _, _, err := r.srv.cfg.Ops.Projects.Rename(ctx, "work/old", "work/new"); err != nil {
		t.Fatal(err)
	}
	got := mustCall(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/old", "name": "work/new"})
	if got["places"] != 0.0 || got["tasks"] != 1.0 || got["pages"] != 1.0 {
		t.Fatalf("rerun %v", got)
	}
}

func TestProjectsLinkRenameRefusesAProjectInsideItself(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/a/b/notes.md", "body": "# Espresso grinder settings\n\nfrom a\n"})
	out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a", "name": "work/a/b"})
	if !failed || !strings.Contains(refusedText(t, out), "inside") {
		t.Errorf("to inside from: %v", out)
	}
	if got := mustCall(t, s, "memory_read", map[string]any{"path": "projects/work/a/b/notes.md"}); got["body"] == nil {
		t.Errorf("the page moved: %v", got)
	}
}

func TestProjectsLinkRenameMergesAChildIntoItsAncestor(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a/b", "name": "work/a/b"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a/b/c", "name": "work/a/b/c"})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a/b.session", "value": map[string]any{"mode": "work"}})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/a/b", "body": "# work/a/b\n\nThe child.\n", "base_rev": 0})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/a/b/c", "body": "# work/a/b/c\n\nThe grandchild.\n", "base_rev": 0})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/a/b/notes.md", "body": "# Espresso grinder settings\n\nfrom b\n"})
	t1 := mustCall(t, s, "tasks_save", map[string]any{"title": "Pay the invoice", "project": "work/a/b"})
	t2 := mustCall(t, s, "tasks_save", map[string]any{"title": "Grandchild task", "project": "work/a/b/c"})

	// the two cards would meet: refused by name, and nothing is half moved
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/a", "body": "# work/a\n\nThe parent.\n", "base_rev": 0})
	out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a/b", "name": "work/a"})
	if text := refusedText(t, out); !failed || !strings.Contains(text, "projects/work/a/card.md") || !strings.Contains(text, "card") {
		t.Fatalf("card clash: %v", out)
	}
	if got := mustCall(t, s, "tasks_get", map[string]any{"id": t1["id"]}); got["task"].(map[string]any)["project"] != "work/a/b" {
		t.Errorf("a task moved on a refusal: %v", got)
	}
	if got := mustCall(t, s, "memory_read", map[string]any{"path": "projects/work/a/b/notes.md"}); got["body"] == nil {
		t.Errorf("a page moved on a refusal: %v", got)
	}
	if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/a/b.session"}); b["origin"] != "own" {
		t.Errorf("a setting moved on a refusal: %v", b)
	}

	// the parent's card out of the way (kept under another name), the merge goes through
	mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": "projects/work/a/card.md", "to": "projects/work/a/parent-notes.md"})
	got := mustCall(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a/b", "name": "work/a"})
	if got["project"] != "work/a" || got["from"] != "work/a/b" || got["places"] != 1.0 || got["settings"] != 1.0 ||
		got["tasks"] != 1.0 || got["pages"] != 2.0 || got["not_moved"] != nil {
		t.Fatalf("merge %v", got)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a/b"}); st["project"] != "work/a" {
		t.Errorf("the child's folder is the ancestor's now: %v", st)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a/b/c"}); st["project"] != "work/a/b/c" {
		t.Errorf("a grandchild keeps its path: %v", st)
	}
	if got := mustCall(t, s, "tasks_get", map[string]any{"id": t1["id"]}); got["task"].(map[string]any)["project"] != "work/a" {
		t.Errorf("task %v", got)
	}
	if got := mustCall(t, s, "tasks_get", map[string]any{"id": t2["id"]}); got["task"].(map[string]any)["project"] != "work/a/b/c" {
		t.Errorf("grandchild task %v", got)
	}
	for _, p := range []string{"projects/work/a/card.md", "projects/work/a/notes.md", "projects/work/a/b/c/card.md"} {
		if got := mustCall(t, s, "memory_read", map[string]any{"path": p}); got["body"] == nil {
			t.Errorf("%s: %v", p, got)
		}
	}
	if b := mustCall(t, s, "settings_get", map[string]any{"key": "project.work/a.session"}); b["origin"] != "own" {
		t.Errorf("setting %v", b)
	}
}

func TestProjectsLinkRefusalsSayTheirOwnFix(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a", "repo": "https://git.example.com/x/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/b", "name": "work/b", "repo": "https://git.example.com/x/b"})
	out, failed := call(t, s, "projects_link", map[string]any{"op": "detach", "dir": "/h/work/nowhere"})
	if text := refusedText(t, out); !failed || !strings.Contains(text, "nothing to detach") || strings.Contains(text, "op=link") {
		t.Errorf("detach: %v", out)
	}
	out, failed = call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a", "name": "work/b"})
	if text := refusedText(t, out); !failed || !strings.Contains(text, "call rename again") || strings.Contains(text, "op=link") {
		t.Errorf("rename: %v", out)
	}
}

func TestProjectsLinkRenameRefusals(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a", "repo": "https://git.example.com/x/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/b", "name": "work/b", "repo": "https://git.example.com/x/b"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/c", "name": "work/c"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/a/notes.md", "body": "# Espresso grinder settings\n\nfrom a\n"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/c/notes.md", "body": "# Quarterly invoice schedule\n\nfrom c\n", "distinct": true})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/a.session", "value": map[string]any{"mode": "work"}})
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/c.session", "value": map[string]any{"mode": "design"}})
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"two repositories":      {map[string]any{"project": "work/a", "name": "work/b"}, "repository"},
		"a clashing setting":    {map[string]any{"project": "work/a", "name": "work/c"}, "session"},
		"the same path":         {map[string]any{"project": "work/a", "name": "work/a"}, "same"},
		"nothing at the source": {map[string]any{"project": "work/zzz", "name": "work/y"}, "no project work/zzz"},
		"a bad new path":        {map[string]any{"project": "work/a", "name": "Not A Path"}, "path"},
	} {
		args := map[string]any{"op": "rename"}
		for k, v := range c.args {
			args[k] = v
		}
		out, failed := call(t, s, "projects_link", args)
		if !failed || !strings.Contains(refusedText(t, out), c.want) {
			t.Errorf("%s: %v", name, out)
		}
	}
	// a page that would land on an existing one
	mustCall(t, s, "settings_set", map[string]any{"key": "project.work/c.session", "value": nil})
	out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a", "name": "work/c"})
	if !failed || !strings.Contains(refusedText(t, out), "projects/work/c/notes.md") {
		// a has a repository and c has none, the settings no longer clash: only the page does
		t.Fatalf("page clash: %v", out)
	}
	// nothing was changed by the refusals
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a"}); st["project"] != "work/a" {
		t.Errorf("session_start %v", st)
	}
}

// A project's own page is <area>/<path>.md, beside its folder: a rename takes it along, so its facts and its tasks' link
// stay together, and the next fact does not make a second page.
func TestProjectsLinkRenameMovesTheProjectsOwnPage(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/old", "name": "work/old"})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/old", "body": "# work/old\n\nWhere we were.\n", "base_rev": 0})
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "card": "work/old/sub", "body": "# work/old/sub\n\nA sub-project.\n", "base_rev": 0})
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Uses sqlite", "about": "work/old"})
	mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Bakes bread", "about": "work/old/sub"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "Pay the invoice", "project": "work/old"})

	// a page already at the new path is named, and nothing moves
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/new.md", "body": "# Espresso grinder\n\nOther.\n"})
	out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/old", "name": "work/new"})
	if text := refusedText(t, out); !failed || !strings.Contains(text, "projects/work/new.md") {
		t.Fatalf("page clash: %v", out)
	}
	mustCall(t, s, "memory_read", map[string]any{"path": "projects/work/old/card.md"})
	mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": "projects/work/new.md", "to": "topics/grinder.md"})

	got := mustCall(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/old", "name": "work/new"})
	if got["pages"] != 2.0 || got["tasks"] != 1.0 || got["not_moved"] != nil {
		t.Fatalf("rename %v", got)
	}
	if b, _ := mustCall(t, s, "memory_read", map[string]any{"path": "projects/work/new.md"})["body"].(string); !strings.Contains(b, "Uses sqlite") {
		t.Errorf("the project's page did not follow: %q", b)
	}
	if out, failed := call(t, s, "memory_read", map[string]any{"path": "projects/work/old.md"}); !failed {
		t.Errorf("the old page is still there: %v", out)
	}
	// a sub-project keeps its path, and its page with it
	mustCall(t, s, "memory_read", map[string]any{"path": "projects/work/old/sub.md"})
	if got := mustCall(t, s, "memory_write", map[string]any{"op": "remember", "text": "Uses postgres", "about": "work/new"}); got["remembered"] != "projects/work/new.md" || got["how"] != "about" {
		t.Errorf("remember after the rename: %v", got)
	}
}

// Two tasks of one project never share a ref: a merge that would bring them together says so before anything moves.
func TestProjectsLinkRenameRefusesTwoTasksWithOneRef(t *testing.T) {
	s := newOpsRig(t).session(t)
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a", "name": "work/a"})
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/work/a/b", "name": "work/a/b"})
	mustCall(t, s, "tasks_save", map[string]any{"title": "In the parent", "project": "work/a", "ref": "TASK-1"})
	child := mustCall(t, s, "tasks_save", map[string]any{"title": "In the child", "project": "work/a/b", "ref": "task-1"})
	out, failed := call(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a/b", "name": "work/a"})
	if text := refusedText(t, out); !failed || !strings.Contains(text, "task-1") {
		t.Fatalf("ref clash: %v", out)
	}
	if st := mustCall(t, s, "session_start", map[string]any{"dir": "/h/work/a/b"}); st["project"] != "work/a/b" {
		t.Errorf("a place moved on a refusal: %v", st)
	}
	mustCall(t, s, "tasks_save", map[string]any{"id": child["id"], "ref": "TASK-2"})
	if got := mustCall(t, s, "projects_link", map[string]any{"op": "rename", "project": "work/a/b", "name": "work/a"}); got["tasks"] != 1.0 || got["not_moved"] != nil {
		t.Errorf("merge %v", got)
	}
}

// A short name finds the one project page that ends with it, unless it is a project of its own.
func TestATaskOfAShortProjectIsNotGivenToALongerOneWithAPage(t *testing.T) {
	s := newOpsRig(t).session(t)
	project := func(title string) any {
		return mustCall(t, s, "tasks_save", map[string]any{"title": title, "project": "foo"})["project"]
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "projects/work/foo.md", "body": "# Espresso grinder\n\nOf work.\n"})
	if got := project("The short name of the only one"); got != "work/foo" {
		t.Errorf("short name: %v", got)
	}
	mustCall(t, s, "projects_link", map[string]any{"op": "create", "dir": "/h/foo", "name": "foo"})
	if got := project("The project of that very name"); got != "foo" {
		t.Errorf("a project of its own, by its place: %v", got)
	}
}
