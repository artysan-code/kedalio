package mcp

import (
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A line keeps its author through moves, long histories and versions put back, and a session start goes by it.
func TestWordsOfTheWebStayTheWebsWhenTheirPageMoves(t *testing.T) {
	const word, dir, project, page = "zanzibar", "/home/alice/work/sun", "work/sun", "projects/work/sun.md"
	type ses = *sdk.ClientSession
	ok := func(t *testing.T, s ses, a map[string]any) {
		t.Helper()
		if r := mustCall(t, s, "memory_write", a); r["refused"] == true {
			t.Fatal(toJSON(r))
		}
	}
	mv := func(t *testing.T, s ses, from, to string) {
		ok(t, s, map[string]any{"op": "move", "from": from, "to": to})
	}
	wr := func(t *testing.T, s ses, p, body string, rev int) {
		ok(t, s, map[string]any{"op": "write", "path": p, "base_rev": rev, "body": body})
	}
	rev := func(t *testing.T, r *rig, p string) int {
		d, err := r.store.Get(ctx, p)
		if err != nil || d == nil {
			t.Fatal(p, err)
		}
		return d.Rev
	}
	edit := func(t *testing.T, s ses, p, f, x string) {
		ok(t, s, map[string]any{"op": "edit", "path": p, "find": f, "replace": x})
	}
	seed := func(t *testing.T, r *rig, cloud, local ses, p string) { // a page of the owner's, opened, with a line of the web
		wr(t, local, p, "# Sunny\n\nThe site of the sun.\n\n- Blue footer.\n", 0)
		wr(t, cloud, p, "# Sunny\n\nThe site of the sun.\n\n- Blue footer.\n- First run zanzibar.\n", rev(t, r, p))
	}
	const p0 = "people/bob/sunny.md"
	cases := map[string]func(t *testing.T, r *rig, cloud, local ses){
		"one move": func(t *testing.T, r *rig, c, l ses) { seed(t, r, c, l, p0); mv(t, l, p0, page) },
		"seven moves": func(t *testing.T, r *rig, c, l ses) {
			seed(t, r, c, l, p0)
			from := p0
			for i := range 6 {
				to := fmt.Sprintf("notes/sunny-%d.md", i)
				mv(t, l, from, to)
				from = to
			}
			mv(t, l, from, page)
		},
		"205 edits": func(t *testing.T, r *rig, c, l ses) {
			seed(t, r, c, l, p0)
			mv(t, l, p0, page)
			was := "Blue footer."
			for i := range 205 {
				x := fmt.Sprintf("Blue footer %d.", i)
				edit(t, l, page, was, x)
				was = x
			}
		},
		"deleted and restored": func(t *testing.T, r *rig, c, l ses) {
			seed(t, r, c, l, p0)
			mv(t, l, p0, page)
			n := rev(t, r, page)
			mustCall(t, l, "memory_delete", map[string]any{"what": "page", "path": page})
			ok(t, l, map[string]any{"op": "restore", "path": page, "rev": n})
		},
		"old path restored after move": func(t *testing.T, r *rig, c, l ses) {
			seed(t, r, c, l, p0)
			n := rev(t, r, p0)
			mv(t, l, p0, "notes/x.md")
			mustCall(t, l, "memory_delete", map[string]any{"what": "page", "path": "notes/x.md"})
			ok(t, l, map[string]any{"op": "restore", "path": p0, "rev": n})
			mv(t, l, p0, page)
		},
		"taken off and restored": func(t *testing.T, r *rig, c, l ses) {
			seed(t, r, c, l, p0)
			mv(t, l, p0, page)
			n := rev(t, r, page)
			edit(t, l, page, "- First run zanzibar.", "- Gone.")
			ok(t, l, map[string]any{"op": "restore", "path": page, "rev": n})
		},
		"relinked": func(t *testing.T, r *rig, c, l ses) {
			wr(t, l, p0, "# Sunny\n\nThe site of the sun.\n", 0)
			wr(t, c, p0, "# Sunny\n\nThe site of the sun.\n\n- First run zanzibar, see [[plan]].\n", rev(t, r, p0))
			mv(t, l, "people/bob/plan.md", "notes/plan-of-bob.md")
			mv(t, l, p0, page)
		},
		"card": func(t *testing.T, r *rig, c, l ses) { seed(t, r, c, l, p0); mv(t, l, p0, "projects/work/sun/card.md") },
		"away and back": func(t *testing.T, r *rig, c, l ses) {
			seed(t, r, c, l, p0)
			mv(t, l, p0, page)
			mv(t, l, page, p0)
			mv(t, l, p0, page)
		},
		"project renamed": func(t *testing.T, r *rig, c, l ses) {
			mustCall(t, l, "projects_link", map[string]any{"op": "create", "dir": "/home/alice/work/moon", "name": "work/moon"})
			seed(t, r, c, l, p0)
			mv(t, l, p0, "projects/work/moon.md")
			mustCall(t, l, "projects_link", map[string]any{"op": "detach", "dir": dir})
			mustCall(t, l, "projects_link", map[string]any{"op": "rename", "project": "work/moon", "name": "work/sun2"})
			mustCall(t, l, "projects_link", map[string]any{"op": "link", "project": "work/sun2", "dir": dir})
		},
		"web's own page moved": func(t *testing.T, r *rig, c, l ses) {
			mustCall(t, c, "memory_write", map[string]any{"op": "remember", "text": "First run zanzibar", "about": "sunflower"})
			for _, p := range webPages(t, r) {
				d, _ := r.store.Get(ctx, p)
				if d != nil && strings.Contains(d.Body, word) {
					mv(t, l, p, page)
				}
			}
		},
	}
	for name, do := range cases {
		t.Run(name, func(t *testing.T) {
			r, cloud, local, _ := webRig(t, true)
			mustCall(t, local, "projects_link", map[string]any{"op": "create", "dir": dir, "name": project})
			do(t, r, cloud, local)
			text, err := r.srv.SessionText(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			for what, s := range map[string]string{"HOOK": text, "session_start": toJSON(mustCall(t, local, "session_start", map[string]any{"dir": dir}))} {
				if i := strings.Index(s, word); i >= 0 {
					t.Errorf("%s holds it: …%s…", what, s[max(0, i-60):min(len(s), i+20)])
				}
			}
		})
	}
}
