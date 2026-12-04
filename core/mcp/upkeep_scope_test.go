package mcp

import (
	"fmt"
	"strings"
	"testing"

	"kedalio/core/memory"
)

// The upkeep writes only where its jobs are: never a project card, the owner's own page or a saved view.
func TestUpkeepCannotWriteCardsOwnerPageOrViews(t *testing.T) {
	for name, areas := range map[string]memory.Areas{"en": memory.AreasEN, "it": memory.AreasIT} {
		t.Run(name, func(t *testing.T) {
			r, _ := upkeepRigIn(t, false, areas)
			self, proj := r.srv.areas.Self, r.srv.areas.Projects
			up := r.upkeepSession(t)
			body := "# X\n\nSome plain text about Alice.\n"
			for name, args := range map[string]map[string]any{
				"card argument": {"op": "write", "card": "demo", "body": body},
				"card edit":     {"op": "edit", "card": "demo", "find": "a", "replace": "b"},
				"card page":     {"op": "write", "path": proj + "/demo/card.md", "body": body},
				"card page odd": {"op": "edit", "path": strings.ToUpper(proj) + "//demo/Card.md", "find": "a", "replace": "b"},
				"owner page":    {"op": "write", "path": self + "/profile.md", "body": body},
				"owner edit":    {"op": "edit", "path": self + "/profile.md", "find": "a", "replace": "b"},
				"view":          {"op": "write", "path": "views/today.md", "body": body},
				"move onto":     {"op": "move", "from": "notes/x.md", "to": self + "/profile.md"},
				"move from":     {"op": "move", "from": proj + "/demo/card.md", "to": "notes/y.md"},
			} {
				out, failed := call(t, up, "memory_write", args)
				if !denied(out, failed) || !strings.Contains(fmt.Sprint(out), "upkeep") {
					t.Errorf("%s: not refused as the upkeep's: %v", name, out)
				}
			}
			// the owner is not limited, and a page the jobs work on passes
			mustCall(t, r.session(t), "memory_write", map[string]any{"op": "write", "path": "notes/cooking.md", "body": cooking})
			mustCall(t, up, "memory_write", map[string]any{"op": "write", "path": "notes/other.md", "body": cooking})
			mustCall(t, up, "memory_write", map[string]any{"op": "append", "where": "diary", "text": "a line the job adds"})
		})
	}
}

// The cap is on the upkeep's revisions of the last 24 hours, not on a run: a new start does not give it back, and a
// delete counts as a write.
func TestUpkeepWriteCapSurvivesANewRunAndCountsDeletes(t *testing.T) {
	r, _ := upkeepRig(t, false)
	up := r.upkeepSession(t)
	st := mustCall(t, up, "memory_upkeep", map[string]any{"op": "start", "job": "hubs"})
	for i := 0; i < upkeepWriteCap; i++ {
		mustCall(t, up, "memory_write", map[string]any{"op": "append", "where": "diary", "text": fmt.Sprintf("line number %d", i)})
	}
	out, failed := call(t, up, "memory_write", map[string]any{"op": "append", "where": "diary", "text": "one too many"})
	if !denied(out, failed) || !strings.Contains(fmt.Sprint(out), "writes") {
		t.Fatalf("write %d = %v", upkeepWriteCap+1, out)
	}
	mustCall(t, up, "memory_upkeep", map[string]any{"op": "end", "run": st["run"], "status": "partial"})
	mustCall(t, up, "memory_upkeep", map[string]any{"op": "start", "job": "logs"})
	out, failed = call(t, up, "memory_write", map[string]any{"op": "append", "where": "diary", "text": "a new run"})
	if !denied(out, failed) {
		t.Fatalf("a new run reset the cap: %v", out)
	}
	out, failed = call(t, up, "memory_delete", map[string]any{"what": "page", "path": "notes/none.md"})
	if !denied(out, failed) || !strings.Contains(fmt.Sprint(out), "writes") {
		t.Fatalf("a delete past the cap = %v", out)
	}
	// the owner has no cap
	for i := 0; i < 3; i++ {
		mustCall(t, r.session(t), "memory_write", map[string]any{"op": "append", "where": "diary", "text": fmt.Sprintf("owner %d", i)})
	}
}

// A move rewrites every page that links to the moved one: the cap counts those writes, not only the call.
func TestUpkeepMoveCountsTheBacklinksItRewritesAgainstTheCap(t *testing.T) {
	r, _ := upkeepRig(t, false)
	for _, p := range []string{"notes/target.md", "notes/a.md", "notes/b.md", "notes/c.md"} {
		body := "# Page\n\nText.\n"
		if p != "notes/target.md" {
			body = "# Page\n\nSee [[target]].\n"
		}
		if _, err := r.srv.cfg.Memory.Write(ctx, p, body, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < upkeepWriteCap-2; i++ {
		if _, err := r.srv.cfg.Memory.Write(ctx, fmt.Sprintf("notes/fill-%d.md", i), "# Fill\n\nText.\n", upkeepAuthor); err != nil {
			t.Fatal(err)
		}
	}
	out, failed := call(t, r.upkeepSession(t), "memory_write", map[string]any{"op": "move", "from": "notes/target.md", "to": "notes/moved.md"})
	if !denied(out, failed) || !strings.Contains(fmt.Sprint(out), "writes") {
		t.Fatalf("a move past the cap = %v", out)
	}
	if d, _ := r.srv.cfg.Memory.Get(ctx, "notes/target.md"); d == nil {
		t.Error("the refused move happened")
	}
}

// remember, delete and move reach pages the caller did not name as a path: the upkeep keeps out of the protected ones there too.
func TestUpkeepCannotReachProtectedPagesByRememberDeleteOrMove(t *testing.T) {
	r, _ := upkeepRig(t, false)
	self, proj := r.srv.areas.Self, r.srv.areas.Projects
	card, owner, view := proj+"/demo/card.md", self+"/profile.md", "views/today.md"
	for _, p := range []string{card, owner, view} {
		if _, err := r.srv.cfg.Memory.Write(ctx, p, "# Profile\n\nAlice keeps this.\n", "owner"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.srv.cfg.Memory.Write(ctx, "notes/linker.md", "# Linker\n\nSee [[profile]] and [[today]] and [[demo]].\n", "owner"); err != nil {
		t.Fatal(err)
	}
	same := func(p string) string {
		d, err := r.srv.cfg.Memory.Get(ctx, p)
		if err != nil || d == nil {
			t.Fatalf("%s: %v %v", p, d, err)
		}
		return d.Body
	}
	before := map[string]string{card: same(card), owner: same(owner), view: same(view)}
	up := r.upkeepSession(t)
	check := func(name, tool string, args map[string]any) {
		t.Helper()
		out, failed := call(t, up, tool, args)
		if !denied(out, failed) {
			t.Errorf("%s: not refused: %v", name, out)
		}
		for p, b := range before {
			if same(p) != b {
				t.Errorf("%s: %s changed", name, p)
			}
		}
	}
	for name, args := range map[string]map[string]any{
		"remember about path":  {"op": "remember", "text": "Alice likes tea", "about": owner},
		"remember about name":  {"op": "remember", "text": "Alice likes tea", "about": "profile"},
		"remember about card":  {"op": "remember", "text": "Alice likes tea", "about": card},
		"remember about view":  {"op": "remember", "text": "Alice likes tea", "about": view},
		"remember new in self": {"op": "remember", "text": "Alice likes tea", "about": self + "/fresh"},
		"remember new view":    {"op": "remember", "text": "Alice likes tea", "about": "views/fresh"},
	} {
		check(name, "memory_write", args)
	}
	for name, p := range map[string]string{"delete card": card, "delete owner": owner, "delete view": view} {
		check(name, "memory_delete", map[string]any{"what": "page", "path": p})
	}
	// a move that would relink a protected page is refused whole
	mustCall(t, r.session(t), "memory_write", map[string]any{"op": "write", "path": "notes/target.md", "body": "# Target\n\nText.\n"})
	if _, err := r.srv.cfg.Memory.Write(ctx, owner, "# Profile\n\nSee [[target]].\n", "owner"); err != nil {
		t.Fatal(err)
	}
	before[owner] = same(owner)
	check("move relinking", "memory_write", map[string]any{"op": "move", "from": "notes/target.md", "to": "notes/moved.md"})
	if d, _ := r.srv.cfg.Memory.Get(ctx, "notes/target.md"); d == nil {
		t.Error("the refused move happened")
	}
}
