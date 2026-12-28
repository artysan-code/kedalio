package mcp

import (
	"context"
	"encoding/json"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/tasks"
)

// 1.15.0 stored a mark before what a web chat wrote (tasks.Marked): in a task's title, steps, notes and log, and in the
// diary line of a task closed. Nobody is shown it there and nobody writes it in a task. Everywhere else the same text is
// whatever somebody typed, and stays.

// readMarks rewrites every text of a call's arguments.
func readMarks(v any, f func(string) string) any {
	switch v := v.(type) {
	case string:
		return f(v)
	case []any:
		for i := range v {
			v[i] = readMarks(v[i], f)
		}
	case map[string]any:
		for k := range v {
			v[k] = readMarks(v[k], f)
		}
	}
	return v
}

// unmarked is a call whose answer, a refusal too, shows no old mark: none at all in a task tool's, and elsewhere none
// in what is said of a task's page or of a day of the diary.
func (s *Server) unmarked(name string, dispatch sdk.ToolHandler) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		res, err := dispatch(ctx, req)
		if res == nil {
			return res, err
		}
		for _, c := range res.Content {
			t, ok := c.(*sdk.TextContent)
			if !ok || !tasks.Marked(t.Text) {
				continue
			}
			if strings.HasPrefix(name, "tasks_") {
				t.Text = tasks.StripMarks(t.Text)
				continue
			}
			dec := json.NewDecoder(strings.NewReader(t.Text))
			dec.UseNumber()
			var answer any
			if dec.Decode(&answer) != nil {
				continue
			}
			var out strings.Builder
			enc := json.NewEncoder(&out)
			enc.SetEscapeHTML(false)
			if enc.Encode(s.unmarkPaths(answer)) == nil {
				t.Text = strings.TrimSuffix(out.String(), "\n")
			}
		}
		return res, err
	}
}

// wroteMarks is whether 1.15.0 wrote marks on the page at path.
func (s *Server) wroteMarks(path string) bool {
	return isTaskPath(path) || areaOf(path) == s.areas.Diary
}

// shownBody is a page's text as memory_read cuts it, so that offsets count what is shown.
func (s *Server) shownBody(path, body string) string {
	if s.wroteMarks(path) {
		return tasks.Unmarked(body)
	}
	return body
}

// unmarkPaths takes the marks out of every object of an answer that says it is of such a page.
func (s *Server) unmarkPaths(v any) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = s.unmarkPaths(v[i])
		}
	case map[string]any:
		if path, ok := v["path"].(string); ok && s.wroteMarks(path) {
			return readMarks(v, tasks.StripMarks)
		}
		for k := range v {
			v[k] = s.unmarkPaths(v[k])
		}
	}
	return v
}
