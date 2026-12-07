package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kedalio/protocol"
)

// upkeepWriteCap is how many revisions (writes, moves, deletes) the upkeep may make in 24 hours. The jobs work on a
// worklist of at most a few dozen items and write two or three pages per item, so going past this is not doing the job:
// a page with injected instructions could be driving it. It is counted in the revisions the upkeep left, so neither a
// new run (memory_upkeep op start) nor a restart gives it back.
const upkeepWriteCap = 200

// upkeepWrite is the upkeep's judgement of a memory_write: it works on notes, logs, hubs and week pages, never on what
// every session reads first (a project card, the owner's own page) or on a saved view, and it makes a bounded number
// of writes per run.
func (s *Server) upkeepWrite(ctx context.Context, a protocol.MemoryWrite) error {
	paths := []string{a.Path, a.From, a.To, a.About}
	if a.Card != "" {
		paths = append(paths, s.rawCardPath(a.Card))
	}
	for _, p := range paths {
		if what := s.upkeepKeepsOut(p); what != "" {
			return refusal("path", "the upkeep does not write "+what, "leave it to the owner; it is not part of a nightly job")
		}
	}
	return s.upkeepWithinCap(ctx, 0)
}

// upkeepWithinCap refuses once the upkeep has left upkeepWriteCap revisions in the last 24 hours. extra is the further
// pages the call rewrites besides the one it names (a move relinks its backlinks), so one call cannot go past the cap by them.
func (s *Server) upkeepWithinCap(ctx context.Context, extra int) error {
	n, err := s.cfg.Memory.RevisionsBy(ctx, upkeepAuthor, time.Now().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	if n+extra >= upkeepWriteCap {
		return refusal("(call)", fmt.Sprintf("the upkeep made its %d writes for these 24 hours", upkeepWriteCap),
			"end the run with a report of what is left; the next run goes on")
	}
	return nil
}

// upkeepKeepsOutAs is upkeepKeepsOut for the caller of a tool: only the upkeep is kept out, so it is "" for anyone else.
func (s *Server) upkeepKeepsOutAs(ctx context.Context, paths ...string) string {
	if s.by(ctx) != upkeepAuthor {
		return ""
	}
	for _, p := range paths {
		if what := s.upkeepKeepsOut(p); what != "" {
			return what
		}
	}
	return ""
}

// upkeepKeepsOut is what a path is among the pages the upkeep may not write, "" when it may. A path is judged as
// spelled and as the memory reads it (slugPath folds case, accents and spaces).
func (s *Server) upkeepKeepsOut(path string) string {
	if path == "" {
		return ""
	}
	for _, p := range []string{path, slugPath(path), legacySlugPath(path)} {
		p = strings.ToLower(strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "/"))
		parts := strings.Split(p, "/")
		switch {
		case parts[0] == "views":
			return "saved views"
		case parts[0] == strings.ToLower(s.areas.Self):
			return "the owner's page"
		case parts[0] == strings.ToLower(s.areas.Projects) && parts[len(parts)-1] == "card.md":
			return "project cards"
		}
	}
	return ""
}
