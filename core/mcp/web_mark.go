package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/tasks"
)

// 1.15.0 stored a mark before what a web chat wrote (tasks.Marked). Nobody is shown it and nobody writes it: it is taken
// out of every text a call gives and every answer. Both work on decoded strings on the way in; on the way out on the
// answer's JSON, which is safe: the mark has no character JSON escapes.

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

// unmarked is a call whose answer, a refusal too, shows no mark.
func unmarked(dispatch sdk.ToolHandler) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		res, err := dispatch(ctx, req)
		if res == nil {
			return res, err
		}
		for _, c := range res.Content {
			if t, ok := c.(*sdk.TextContent); ok {
				t.Text = tasks.StripMarks(t.Text)
			}
		}
		return res, err
	}
}
