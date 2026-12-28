package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/tasks"
)

// The one place where the web's mark changes form (tasks.WebMark): what a client at home reads has it written out, and
// what it gives back is the mark again; a chat on the web reads none and writes none, the server puts it in its tasks.
// It works on decoded strings on the way in. On the way out it works on the answer's JSON, which is safe: the mark and
// the sentence have no character JSON escapes, and the sentence none that would end a string.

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

// marked is a call whose answer, a refusal too, shows the mark as its caller reads it.
func (s *Server) marked(dispatch sdk.ToolHandler) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		res, err := dispatch(ctx, req)
		if res == nil {
			return res, err
		}
		show := tasks.ShowMarks
		for _, c := range res.Content {
			if t, ok := c.(*sdk.TextContent); ok {
				t.Text = show(t.Text)
			}
		}
		return res, err
	}
}
