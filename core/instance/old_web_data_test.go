package instance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// What a data folder written by 1.15.0 holds of web chats: a page of the web, a task whose title, one step and one line
// of the notes carry the mark, and the diary line naming it. Raw stored text, as that release wrote it.
var writtenBy115 = map[string]string{
	"web/notes/tea.web.md": "---\nkind: source\nis: web\norigin: a web chat\n---\n# Tea (from the web)\n\nSaid in web chats, one line at a time.\n\n## Notes\n\n- Alice drinks zanzibar tea (from the web, 2026-12-01)\n",
	"tasks/t-20261201-aaaaaa.md": "---\nid: \"t-20261201-aaaaaa\"\nkind: \"task\"\ntitle: \"⟨web⟩ Pay the plumber\"\nstatus: \"todo\"\npriority: 1\n" +
		"labels: [\"home\",\"to-confirm\",\"web-words\"]\ncreated: \"2026-12-01\"\nupdated: \"2026-12-01\"\n---\n# ⟨web⟩ Pay the plumber\n\n" +
		"## Steps\n\n- [ ] ⟨web⟩ Ask Marta about the kettle\n- [ ] Call Bob\n\nMarta keeps the ⟨web⟩ spare key.\n",
	"diary/2026-12-01.md": "# 2026-12-01\n\n- 09:00 [[t-20261201-aaaaaa]] ⟨web⟩ Pay the plumber: done\n",
}

// words is every word of a stored file, apart from the mark, the labels and the day it was last saved.
func words(body string) []string {
	body = regexp.MustCompile(`(?m)^(labels|updated): .*$`).ReplaceAllString(body, "")
	return strings.Fields(strings.ReplaceAll(body, "⟨web⟩ ", ""))
}

type ownerTransport struct{}

func (ownerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+testOptions("").Token)
	return http.DefaultTransport.RoundTrip(r)
}

func TestADataFolderOfAReleaseWithWebChatsLosesNoWord(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	dir := t.TempDir()
	old, err := testOptions(dir).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for path, body := range writtenBy115 {
		if _, err := old.store.Write(ctx, path, body, "oauth:Claude [cloud]"); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	inst, err := testOptions(dir).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); inst.Close() })
	srv := httptest.NewServer(inst.Handler)
	t.Cleanup(srv.Close)
	s, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx,
		&sdk.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: ownerTransport{}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	call := func(tool string, args map[string]any) string {
		t.Helper()
		res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			b, _ := json.Marshal(res)
			t.Fatalf("%s %v: %v %s", tool, args, err, b)
		}
		text := res.Content[0].(*sdk.TextContent).Text
		if strings.Contains(text, `"refused":true`) {
			t.Fatalf("%s %v: %s", tool, args, text)
		}
		for _, no := range []string{"⟨web", "said there by the owner", "to-confirm", "web-words", "not confirmed", "wait for"} {
			if strings.Contains(text, no) {
				t.Errorf("%s %v shows %q: %s", tool, args, no, text)
			}
		}
		return text
	}

	// read all of it
	for path := range writtenBy115 {
		got := call("memory_read", map[string]any{"path": path})
		if !strings.Contains(got, "Said in web chats") && !strings.Contains(got, "Pay the plumber") {
			t.Errorf("%s: %s", path, got)
		}
	}
	call("tasks_get", map[string]any{"id": "t-20261201-aaaaaa"})
	call("tasks_list", map[string]any{"notes": true})
	call("tasks_brief", map[string]any{})
	call("session_start", map[string]any{})
	call("memory_recall", map[string]any{"query": "plumber zanzibar tea"})

	// save each once
	call("tasks_save", map[string]any{"id": "t-20261201-aaaaaa", "log": "seen"})
	call("memory_write", map[string]any{"op": "append", "where": "diary", "text": "paid"})
	call("memory_write", map[string]any{"op": "edit", "path": "web/notes/tea.web.md", "find": "zanzibar tea", "replace": "zanzibar tea daily"})

	for path, before := range writtenBy115 {
		d, err := inst.store.Get(ctx, path)
		if err != nil || d == nil {
			t.Fatal(path, err)
		}
		left := map[string]int{}
		for _, w := range words(d.Body) {
			left[w]++
		}
		for _, w := range words(before) {
			if left[w]--; left[w] < 0 {
				t.Errorf("%s lost %q:\n%s", path, w, d.Body)
			}
		}
		// the diary is only added to: its old marks stay stored, and are never shown
		if !strings.HasPrefix(path, "diary/") && strings.Contains(d.Body, "⟨web") {
			t.Errorf("%s still holds a mark:\n%s", path, d.Body)
		}
		if path == "tasks/t-20261201-aaaaaa.md" && !strings.Contains(d.Body, `labels: ["home"]`) {
			t.Errorf("%s labels:\n%s", path, d.Body)
		}
	}
}
