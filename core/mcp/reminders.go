package mcp

import (
	"context"
	"log/slog"

	"kedalio/core/tasks"
	"kedalio/protocol"
)

// The feature reminders: a recall about a subject brings back the open tasks about it. It adds one key to the answer and
// changes neither the ranking nor the pages; nothing runs while the feature is off.

// maxReminders is the most tasks a recall brings back.
const maxReminders = 3

// remindersFor are the tasks to bring back with a recall's answer, nil (so no key) when the feature is off, the question
// is empty (the core, not a subject), the caller may not read tasks, or no task is about a returned page. A failure only
// costs the reminders: the answer is the recall's.
func (s *Server) remindersFor(ctx context.Context, query string, pages []recallPageOut) []tasks.Reminder {
	if query == "" || len(pages) == 0 || !s.enabled(ctx).Has("reminders") {
		return nil
	}
	// a narrowed caller sees a task's title only where it may read tasks anyway
	if p := s.policyOf(ctx); p != nil && !(p.may[protocol.ToolTasksList] && p.may[protocol.ToolTasksGet]) {
		return nil
	}
	paths := make([]string, len(pages))
	for i, p := range pages {
		paths[i] = p.Path
	}
	out, err := s.cfg.Tasks.Reminders(ctx, paths, maxReminders)
	if err != nil {
		slog.Warn("reminders unavailable", "err", err)
		return nil
	}
	return out
}
