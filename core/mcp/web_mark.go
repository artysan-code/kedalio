package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/protocol"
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
		if s.webChat(ctx) { // a chat on the web may be all its owner has: there these are their own words
			show = tasks.StripMarks
		}
		for _, c := range res.Content {
			if t, ok := c.(*sdk.TextContent); ok {
				t.Text = show(t.Text)
			}
		}
		return res, err
	}
}

// webWriter is whether what the caller writes in a task is a web chat's: with no assistant at home it is the owner's.
func (s *Server) webWriter(ctx context.Context) bool { return s.webChat(ctx) && !s.cfg.WebOnly }

// webFields refuses what a web chat would put in a field of a task's line that the memory does not have already.
func (s *Server) webFields(ctx context.Context, q protocol.TasksSave) error {
	if err := tasks.CheckWebSteps(q.StepsAdd); err != nil {
		return err
	}
	field, err := s.cfg.Tasks.NewToTheMemory(ctx, q)
	if err != nil {
		return err
	}
	if field == "" && q.Project != nil && projects.CleanPath(*q.Project) != "" {
		_, fits, err := s.fullProject(ctx, *q.Project)
		if err != nil {
			return err
		}
		if len(fits) != 1 {
			field = "project"
		}
	}
	if field == "" {
		return nil
	}
	return refusal(field, "from a web chat this takes only what the memory already has", "leave it out and say it in `log`")
}
