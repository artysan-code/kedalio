package mcp

import (
	"strings"
	"testing"

	"kedalio/core/mirror"
)

// Fake keys are built at run time: a literal one in the source would be flagged by secret scanners.
const (
	ghpFake   = "gh" + "p_abcdefghijklmnop1234567890abcdefghij"
	awsFake   = "AK" + "IAIOSFODNN7EXAMPLE"
	tokenPath = "notes/" + ghpFake + ".md"
)

// Names that only start like a token are notes: the path rule wants a key in its real shape.
func TestAPathThatOnlyLooksLikeATokenIsKept(t *testing.T) {
	r := newRig(t, swordfishMask)
	s := r.session(t)
	for i, path := range []string{"notes/sk-learn-notes.md", "notes/sk-learn-with-pipelines.md", "notes/ghp_notes.md",
		"notes/akia-festival.md", "notes/xoxo-hugs-and-kisses.md"} {
		mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": path, "distinct": true,
			"body": "# Note " + strings.Repeat("x", i+1) + "\n\nA note about something."})
	}
	mustCall(t, s, "memory_sources", map[string]any{"op": "save", "name": "sk-learn docs"})
}

func TestPathSecretAcrossTheWritingOps(t *testing.T) {
	r := newRig(t, swordfishMask)
	s := r.session(t)
	mustCall(t, s, "memory_write", map[string]any{"op": "write", "path": "notes/tea.md", "body": "# Tea\n\nHow the owner likes tea."})
	// a page that holds a secret path from before the check: it can be moved and deleted, not edited
	if _, err := r.store.Write(ctx, tokenPath, "# Old\n\nAn old page, green tea.\n", "test"); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string]map[string]any{
		"edit of a page at a secret path": {"op": "edit", "path": tokenPath, "find": "green", "replace": "black"},
		"write over it":                   {"op": "write", "path": tokenPath, "body": "# Old\n\nNew text.", "distinct": true},
	} {
		out, _ := call(t, s, "memory_write", args)
		all := strings.Join(strings.Fields(wordsOf(out)), " ")
		if out["refused"] != true || !strings.Contains(all, "path contains") || !strings.Contains(all, "move") {
			t.Errorf("%s: %v", name, out)
		}
	}
	// remember makes a page named by `about`: the name is the page's title as well, so the body check refuses it too
	if out, _ := call(t, s, "memory_write", map[string]any{"op": "remember", "text": "Alice takes sugar",
		"about": ghpFake}); out["refused"] != true {
		t.Errorf("remember to a secret name: %v", out)
	}
	mustCall(t, s, "memory_write", map[string]any{"op": "move", "from": tokenPath, "to": "notes/old.md"})
	mustCall(t, s, "memory_write", map[string]any{"op": "edit", "path": "notes/old.md", "find": "green", "replace": "black"})
	if _, err := r.store.Write(ctx, tokenPath, "# Older\n\nAnother old page.\n", "test"); err != nil {
		t.Fatal(err)
	}
	mustCall(t, s, "memory_delete", map[string]any{"what": "page", "path": tokenPath})
	// append goes to the diary and the inbox, whose paths the core makes: an ordinary line still goes through
	mustCall(t, s, "memory_write", map[string]any{"op": "append", "text": "a line in the diary"})
}

func TestImportJudgeRefusesASecretPathOfABookPage(t *testing.T) {
	r := newRig(t, swordfishMask)
	for _, path := range []string{"views/" + ghpFake + ".md", "tasks/" + awsFake + ".md"} {
		reasons, err := r.srv.ImportJudge(ctx, path, "# x\n")
		all := strings.Join(reasons, "|")
		if err != nil || !strings.Contains(all, "its path contains what looks like a secret") {
			t.Errorf("%s: %v %v", path, reasons, err)
		}
		if strings.Contains(all, "ghp_") || strings.Contains(all, "AKIA") {
			t.Errorf("%s: the reasons quote the path: %v", path, reasons)
		}
	}
	if reasons, _ := r.srv.ImportJudge(ctx, "views/mine.md", "# x\n"); strings.Contains(strings.Join(reasons, "|"), "path contains") {
		t.Errorf("an ordinary view path: %v", reasons)
	}
}

func importSays(refused, leftOut []string) string {
	return strings.Join(append(refused, leftOut...), "|")
}

func TestImportCheckProjectsRefusesASecretPathWithoutEchoingIt(t *testing.T) {
	r := newRig(t, swordfishMask)
	pj := &mirror.Projects{Projects: []mirror.Project{{Path: ghpFake}, {Path: "work/b"}},
		Ignored: []string{"/srv/example/" + ghpFake}}
	out := importSays(r.srv.ImportCheckProjects(pj))
	if !strings.Contains(out, "project 1") || !strings.Contains(out, "ignored folder 1") || strings.Contains(out, "ghp_") {
		t.Errorf("reasons: %s", out)
	}
}

func TestSourcesRefuseASecretInTheCollectionAndInWhatIsExtracted(t *testing.T) {
	r := newRig(t, swordfishMask)
	s := r.session(t)
	for name, args := range map[string]map[string]any{
		"name":        {"op": "save", "name": ghpFake},
		"description": {"op": "save", "name": "Cloud", "description": "key " + awsFake},
		"version":     {"op": "save", "name": "Cloud", "version": "swordfish"},
	} {
		out, _ := call(t, s, "memory_sources", args)
		if out["refused"] != true || !strings.Contains(problemOf(out), "looks like a secret") {
			t.Errorf("save %s: %v", name, out)
		}
	}
	if cols := mustCall(t, s, "memory_list", map[string]any{"what": "collections"})["collections"]; cols != nil && len(cols.([]any)) != 0 {
		t.Errorf("a refused collection was kept: %v", cols)
	}
	id := mustCall(t, s, "memory_sources", map[string]any{"op": "save", "name": "Cloud"})["id"].(string)
	// base64 text is read by the core, so only the extracted text shows the key
	b64 := "IyBLZXlzCgpUaGUga2V5IGlzIEFLSUFJT1NGT0ROTjdFWEFNUExFLg==" // a file with an AWS key in its text
	for name, args := range map[string]map[string]any{
		"base64 text":       {"file_name": "k.md", "base64": b64},
		"image description": {"file_name": "k.md", "text": "# Keys\n\nNothing.", "image_description": "a card with " + ghpFake},
	} {
		args["op"], args["collection"] = "add_document", id
		out, _ := call(t, s, "memory_sources", args)
		if out["refused"] != true || !strings.Contains(problemOf(out), "looks like a secret") || strings.Contains(problemOf(out), "AKIA") {
			t.Errorf("%s: %v", name, out)
		}
	}
	if got, _ := mustCall(t, s, "memory_list", map[string]any{"what": "documents", "collection": id})["documents"].([]any); len(got) != 0 {
		t.Errorf("a refused document was stored: %v", got)
	}
}
