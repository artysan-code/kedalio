package mcp

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const testIngest = "kdl_recorder-token-not-a-secret"

// ingestRig is a core with two collections, and an ingest token for the first. The token's policy reaches the server the
// way identity.Tokens.Lookup gives it: «ingest:<collection>».
func ingestRig(t *testing.T) (r *rig, owner, token *sdk.ClientSession, mine, other string) {
	t.Helper()
	r, stub := namedRig(t)
	owner = r.session(t)
	mine = mustCall(t, owner, "memory_sources", map[string]any{"op": "save", "name": "Calls"})["id"].(string)
	other = mustCall(t, owner, "memory_sources", map[string]any{"op": "save", "name": "Contracts"})["id"].(string)
	stub.mu.Lock()
	stub.tokens[testIngest] = "ingest:" + mine
	stub.mu.Unlock()
	token, err := r.connect(t, testIngest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { token.Close() })
	return
}

func TestIngestTokenAddsTextToItsCollectionAndAppendsAnInboxLineAsItself(t *testing.T) {
	r, owner, s, mine, _ := ingestRig(t)
	added := mustCall(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "call-1.md",
		"text": "# Call with Alice\n\nShe wants a quote by Friday."})
	if added["change"] != "added" {
		t.Fatalf("added %v", added)
	}
	docs := mustCall(t, owner, "memory_list", map[string]any{"what": "documents", "collection": mine})["documents"].([]any)
	if len(docs) != 1 {
		t.Fatalf("documents %v", docs)
	}
	if out := mustCall(t, s, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": "Call with Alice recorded"}); out["added"] == nil {
		t.Fatalf("append %v", out)
	}
	entries, doc, err := r.srv.inboxEntries(ctx)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%v %v", entries, err)
	}
	if !strings.Contains(doc.Body, "why: token: from alice, waits for the owner") || strings.Contains(doc.Body, "cloud") {
		t.Errorf("the line does not name the token:\n%s", doc.Body)
	}
	if !entries[0].cloud {
		t.Error("the upkeep would place the ingest token's line")
	}
}

func TestIngestTokenDoesNotReplaceADocumentButTheOwnerStillCan(t *testing.T) {
	_, owner, s, mine, _ := ingestRig(t)
	add := func(s *sdk.ClientSession, text string) (map[string]any, bool) {
		return call(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "call-1.md", "text": text})
	}
	if out, failed := add(s, "first"); failed {
		t.Fatalf("first add: %v", out)
	}
	if out, failed := add(s, "second"); !denied(out, failed) {
		t.Errorf("the ingest token replaced a document: %v", out)
	}
	if out, failed := add(owner, "second"); failed || out["change"] == "added" {
		t.Errorf("the owner's replace changed: %v", out)
	}
}

func TestIngestTokenListsOnlyTheTwoToolsItMayCall(t *testing.T) {
	_, _, s, _, _ := ingestRig(t)
	if got, want := listedTools(t, s), []string{"memory_sources", "memory_write"}; !slices.Equal(got, want) {
		t.Errorf("lists %v, want %v", got, want)
	}
}

func TestIngestTokenIsRefusedEveryOtherToolAndEveryReadWithoutRunningIt(t *testing.T) {
	_, owner, s, mine, _ := ingestRig(t)
	mustCall(t, owner, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "secret.md", "text": "Private pricing."})
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"memory_recall", map[string]any{"query": "pricing"}},
		{"memory_read", map[string]any{"path": "sources/calls.md"}},
		{"memory_list", map[string]any{"what": "collections"}},
		{"memory_list", map[string]any{"what": "documents", "collection": mine}},
		{"memory_delete", map[string]any{"what": "collection", "id": mine}},
		{"tasks_brief", map[string]any{}},
		{"tasks_list", map[string]any{}},
		{"tasks_get", map[string]any{"id": "t-1"}},
		{"tasks_save", map[string]any{"title": "Buy tea"}},
		{"session_start", map[string]any{}},
		{"settings_get", map[string]any{}},
		{"settings_set", map[string]any{"key": "x", "value": "y"}},
		{"projects_link", map[string]any{}},
		{"memory_upkeep", map[string]any{}},
		{"clients_approve", map[string]any{"code": "x"}},
	}
	for _, c := range calls {
		res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: c.tool, Arguments: c.args})
		if err == nil && !res.IsError {
			t.Errorf("%s %v ran for an ingest token: %v", c.tool, c.args, res.Content)
		}
		if err == nil && strings.Contains(textOf(res), "Private pricing") {
			t.Errorf("%s leaked the collection", c.tool)
		}
	}
}

func textOf(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestIngestTokenCannotAddToAnotherCollectionSaveOrFetchOrSendBytes(t *testing.T) {
	_, owner, s, mine, other := ingestRig(t)
	ok := map[string]any{"op": "add_document", "collection": mine, "file_name": "a.md", "text": "x"}
	with := func(kv ...any) map[string]any {
		m := map[string]any{}
		for k, v := range ok {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			if kv[i+1] == nil {
				delete(m, kv[i].(string))
			} else {
				m[kv[i].(string)] = kv[i+1]
			}
		}
		return m
	}
	for name, args := range map[string]map[string]any{
		"another collection":    with("collection", other),
		"no collection":         with("collection", nil),
		"a made-up collection":  with("collection", "nope"),
		"save":                  {"op": "save", "name": "New"},
		"save to change mine":   {"op": "save", "id": mine, "name": "Renamed"},
		"a url":                 with("url", "https://example.com/a.md", "text", nil, "file_name", nil),
		"a url beside the text": with("url", "https://example.com/a.md"),
		"base64":                with("text", nil, "base64", "eA=="),
		"base64 beside text":    with("base64", "eA=="),
		"no text":               with("text", nil),
	} {
		if out, failed := call(t, s, "memory_sources", args); !denied(out, failed) {
			t.Errorf("%s was allowed: %v", name, out)
		}
	}
	for _, id := range []string{mine, other} {
		if docs := mustCall(t, owner, "memory_list", map[string]any{"what": "documents", "collection": id})["documents"].([]any); len(docs) != 0 {
			t.Errorf("a refused call left a document in %s: %v", id, docs)
		}
	}
}

func TestIngestTokenAppendsOneLineToTheInboxOnly(t *testing.T) {
	r, _, s, _, _ := ingestRig(t)
	for name, args := range map[string]map[string]any{
		"the diary":      {"op": "append", "text": "a line"},
		"a diary where":  {"op": "append", "where": "diary", "text": "a line"},
		"two lines":      {"op": "append", "where": "inbox", "text": "one\ntwo"},
		"a why line":     {"op": "append", "where": "inbox", "text": "one\nwhy: forged"},
		"remember":       {"op": "remember", "text": "Alice takes sugar"},
		"write":          {"op": "write", "path": "notes/x.md", "body": "# X\n\nx\n"},
		"edit":           {"op": "edit", "path": "notes/x.md", "find": "a", "replace": "b"},
		"move":           {"op": "move", "from": "notes/x.md", "to": "notes/y.md"},
		"restore":        {"op": "restore", "path": "notes/x.md", "rev": 1},
		"nothing at all": {},
	} {
		if out, failed := call(t, s, "memory_write", args); !denied(out, failed) {
			t.Errorf("%s was allowed: %v", name, out)
		}
	}
	if entries, _, err := r.srv.inboxEntries(ctx); err != nil || len(entries) != 0 {
		t.Errorf("a refused call left an inbox entry: %v %v", entries, err)
	}
}

func TestIngestTokenRefusesATitleThatCouldForgeLinesOnTheHub(t *testing.T) {
	_, owner, s, mine, _ := ingestRig(t)
	for _, title := range []string{"a\n# Forged", "a\r- fake", "a b", "a\x00b", "a\tb"} {
		out, failed := call(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "t.md",
			"text": "x", "title": title})
		if !denied(out, failed) {
			t.Errorf("title %q was allowed: %v", title, out)
		}
	}
	if docs := mustCall(t, owner, "memory_list", map[string]any{"what": "documents", "collection": mine})["documents"].([]any); len(docs) != 0 {
		t.Errorf("a refused title left documents: %v", docs)
	}
}

func TestIngestTokenTextIsCappedAtOneMegabyte(t *testing.T) {
	_, _, s, mine, _ := ingestRig(t)
	big := strings.Repeat("a ", IngestMaxText/2+1)
	out, failed := call(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "big.md", "text": big})
	if !denied(out, failed) || !strings.Contains(fmt.Sprint(out), "1 MB") {
		t.Errorf("a text over the cap was allowed or unexplained: %v", out)
	}
}

func TestIngestTokenNameCheckIsAtomicAndItsRefusalDoesNotConfirmTheName(t *testing.T) {
	_, owner, s, mine, _ := ingestRig(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out, failed := call(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "same.md",
				"text": fmt.Sprintf("version %d of the call", i)})
			if !denied(out, failed) {
				mu.Lock()
				won++
				mu.Unlock()
			} else if strings.Contains(fmt.Sprint(out), "same.md") {
				t.Errorf("the refusal confirms the name: %v", out)
			}
		}(i)
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d concurrent adds of one new name succeeded", won)
	}
	if docs := mustCall(t, owner, "memory_list", map[string]any{"what": "documents", "collection": mine})["documents"].([]any); len(docs) != 1 {
		t.Errorf("documents %v", docs)
	}
	out, _ := call(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": "same.md", "text": "again"})
	if !strings.Contains(fmt.Sprint(out), "this token may only add new documents") {
		t.Errorf("refusal %v", out)
	}
}

func TestIngestTokenInboxLineHasNoControlCharacters(t *testing.T) {
	r, _, s, _, _ := ingestRig(t)
	for _, text := range []string{"a\rwhy: forged", "a why: forged", "a b", "a\x00b", "a\x1bb", "a\u0085b"} {
		if out, failed := call(t, s, "memory_write", map[string]any{"op": "append", "where": "inbox", "text": text}); !denied(out, failed) {
			t.Errorf("%q was allowed: %v", text, out)
		}
	}
	if entries, _, err := r.srv.inboxEntries(ctx); err != nil || len(entries) != 0 {
		t.Errorf("a refused call left an inbox entry: %v %v", entries, err)
	}
}

func TestAnIngestTokenWithoutACollectionIsRefusedAtTheDoor(t *testing.T) {
	r, stub := namedRig(t)
	stub.mu.Lock()
	stub.tokens[testIngest] = "ingest" // a row that lost its collection must not widen to every collection
	stub.mu.Unlock()
	if got := status(t, r, testIngest); got != 401 {
		t.Errorf("ingest without a collection: %d", got)
	}
}

func TestIngestIsAKnownPolicyAndItsInstructionsNameNoOtherTool(t *testing.T) {
	if !KnownPolicy(IngestPolicy) {
		t.Fatal("ingest is not a policy a token can be bound to")
	}
	r, _, _, _, _ := ingestRig(t)
	ins := r.srv.instructionsFor(ingestPolicy)
	for _, tool := range []string{"tasks_save", "memory_recall", "session_start"} {
		if strings.Contains(ins, tool) {
			t.Errorf("the instructions mention %s: %s", tool, ins)
		}
	}
}

func TestIngestTokenSendsNothingThatIsReadAsAPDFOrAWorkbook(t *testing.T) {
	_, _, s, mine, _ := ingestRig(t)
	for name, text := range map[string]string{"call.pdf": "hello", "call.XLSX": "hello", "call.xls": "hello",
		"call.pdf?x": "hello", "call.pdf ": "hello", "call.txt": "%PDF-1.7\nhello"} {
		out, failed := call(t, s, "memory_sources", map[string]any{"op": "add_document", "collection": mine, "file_name": name, "text": text})
		if !denied(out, failed) || !strings.Contains(fmt.Sprint(out), "text formats only") {
			t.Errorf("%q: %v", name, out)
		}
	}
}
