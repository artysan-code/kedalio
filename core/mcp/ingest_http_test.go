package mcp

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// rawPost is what docs/integrations.md tells an outside tool to send: one JSON-RPC request in a POST, a bearer token and
// the two Accept types, with no initialize and no session. It returns the status and the body.
func rawPost(t *testing.T, r *rig, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("POST", r.http.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func rawCall(tool, args string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
}

// The documented recorder calls, as plain HTTP: one tools/call each, no initialize, no session header.
func TestIngestTokenWorksWithPlainHTTPAndNoHandshake(t *testing.T) {
	r, owner, _, mine, other := ingestRig(t)

	code, out := rawPost(t, r, testIngest, rawCall("memory_sources",
		`{"op":"add_document","collection":"`+mine+`","file_name":"call-1.md","text":"# Call with Alice\n\nQuote by Friday."}`))
	if code != 200 || !strings.Contains(out, `"id":1`) || !strings.Contains(out, `\"change\":\"added\"`) {
		t.Fatalf("add_document: %d %s", code, out)
	}
	code, out = rawPost(t, r, testIngest, rawCall("memory_write", `{"op":"append","where":"inbox","text":"Call with Alice recorded"}`))
	if code != 200 || !strings.Contains(out, `inbox/inbox.md`) {
		t.Fatalf("append: %d %s", code, out)
	}
	if docs := mustCall(t, owner, "memory_list", map[string]any{"what": "documents", "collection": mine})["documents"].([]any); len(docs) != 1 {
		t.Fatalf("documents %v", docs)
	}

	// a refusal is a 200 with the reason in the result, not an HTTP error (a bad argument also sets isError)
	code, out = rawPost(t, r, testIngest, rawCall("memory_sources",
		`{"op":"add_document","collection":"`+mine+`","file_name":"call-1.md","text":"again"}`))
	if code != 200 || !strings.Contains(out, `\"refused\":true`) || !strings.Contains(out, "only add new documents") {
		t.Fatalf("same name: %d %s", code, out)
	}
	code, out = rawPost(t, r, testIngest, rawCall("memory_sources",
		`{"op":"add_document","collection":"`+other+`","file_name":"x.md","text":"x"}`))
	if code != 200 || !strings.Contains(out, `\"errors\":[{\"field\":\"collection\"`) || !strings.Contains(out, `"isError":true`) {
		t.Fatalf("other collection: %d %s", code, out)
	}
	// a tool the token does not have is a JSON-RPC error
	code, out = rawPost(t, r, testIngest, rawCall("memory_list", `{"what":"documents"}`))
	if code != 200 || !strings.Contains(out, `"error"`) || !strings.Contains(out, "unknown tool") {
		t.Fatalf("read: %d %s", code, out)
	}
	// no token, a wrong token: 401
	for _, tok := range []string{"", "kdl_wrong"} {
		if code, _ := rawPost(t, r, tok, rawCall("memory_write", `{"op":"append","where":"inbox","text":"x"}`)); code != 401 {
			t.Errorf("token %q: status %d", tok, code)
		}
	}
}
