package mcp

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// The feature otherwise: a line saved that says what a line the memory holds says, with another number or date, is told
// in the write's answer (`said_before`). It only tells: the write is done before this runs, and a model that does not
// answer, a timeout or any error leaves the answer as it was. Nothing here runs while the feature is off.

const (
	// saidWait is the one time budget of the whole check, the model's call and the word searches together; embedWait is
	// the most a write waits for the model anywhere else.
	saidWait = embedWait / 2
	// saidRest is how long the check is left alone after the model failed or timed out.
	saidRest = 5 * time.Minute
	// saidPages is how many pages of the word search for an added line are read, saidPagesAll in all.
	saidPages, saidPagesAll = 5, 10
	saidLineChars           = 300
)

// saidLine is one entry of said_before: where the memory said it, and what it said.
type saidLine struct {
	Path string `json:"path"`
	Line string `json:"line"`
}

// withSaidBefore adds said_before to the answer of a memory_write that has succeeded. The answer comes back as it was
// when the feature is off, the write is not one it applies to, or nothing is found.
func (s *Server) withSaidBefore(ctx context.Context, raw []byte, res any) any {
	var op string
	var path string
	var rev int
	switch r := res.(type) {
	case *written:
		op, path, rev = "write", r.Written, r.Rev
	case *remembered:
		op, path, rev = "remember", r.Remembered, r.rev
	case map[string]any:
		// append only ever adds to the inbox or the diary, which are no settled facts
		if p, ok := r["edited"].(string); ok {
			op, path = "edit", p
		}
		rev, _ = r["rev"].(int)
	}
	if op == "" || rev == 0 || s.by(ctx) == upkeepAuthor || s.cfg.Embedder == nil || s.cfg.Search == nil {
		return res
	}
	// what a caller may not read through memory_recall is never said to it; what waits in the inbox is not in the memory yet
	if p := s.policyOf(ctx); p != nil && (p.waits || !p.may[protocol.ToolMemoryRecall]) {
		return res
	}
	if a, err := decode[protocol.MemoryWrite](raw); err != nil || a.Card != "" || !s.enabled(ctx).Has("otherwise") {
		return res
	}
	if s.skipsSaid(path) || time.Now().UnixNano() < s.saidPause.Load() {
		return res
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, saidWait)
	defer cancel()
	found, err := s.saidBefore(ctx, path, rev)
	if err != nil {
		if parent.Err() == nil {
			s.saidPause.Store(time.Now().Add(saidRest).UnixNano())
		}
		slog.Debug("said_before unavailable", "err", err)
		return res
	}
	if len(found) == 0 {
		return res
	}
	switch r := res.(type) {
	case *written:
		r.SaidBefore = found
	case *remembered:
		r.SaidBefore = found
	case map[string]any:
		r["said_before"] = found
	}
	return res
}

// skipsSaid: the pages whose lines are no settled facts: the tasks', the logs, a project's card.
func (s *Server) skipsSaid(path string) bool {
	return isTask(path) || s.isLog(areaOf(path)) || (areaOf(path) == s.areas.Projects && strings.HasSuffix(path, "/card.md"))
}

// holdsFacts is whether a page's lines count: an episode or a source records what was said, a page past its until no longer holds.
func (s *Server) holdsFacts(d *memory.Doc, today string) bool {
	if d == nil || s.skipsSaid(d.Path) {
		return false
	}
	switch d.Kind {
	case memory.KindEpisode, memory.KindSource, memory.KindTask:
		return false
	}
	return memory.FactsOf(d.Body).ExpiredOn(today) == ""
}

// saidBefore: the lines the revision rev of path added, against the lines the page keeps and the fact lines of the best
// pages of the word search for each of them.
func (s *Server) saidBefore(ctx context.Context, path string, rev int) ([]saidLine, error) {
	cur, err := s.cfg.Memory.Get(ctx, path)
	if err != nil || cur == nil || cur.Rev != rev {
		return nil, err // a page written again meanwhile is another write's to tell
	}
	before := ""
	if rev > 1 {
		old, err := s.cfg.Memory.Revision(ctx, path, rev-1)
		if err != nil || old == nil {
			return nil, err
		}
		before = old.Body
	}
	today := tasks.DayOf(time.Now(), s.zone)
	if !s.holdsFacts(cur, today) {
		return nil, nil
	}
	added := memory.AddedFacts(before, cur.Body, memory.SaidAdded)
	if len(added) == 0 {
		return nil, nil
	}
	var held []memory.SaidLine
	for _, l := range memory.StayingFacts(before, cur.Body) {
		held = append(held, memory.SaidLine{Path: path, Line: l})
	}
	seen := map[string]bool{path: true}
	for _, a := range added {
		res, err := s.cfg.Search.Search(ctx, a, search.Options{Limit: saidPages, Scope: search.Scope{Kind: search.ScopeWiki}})
		if err != nil {
			return nil, err
		}
		for _, r := range res.Results {
			if seen[r.Path] || len(seen) > saidPagesAll {
				continue
			}
			seen[r.Path] = true
			d, err := s.cfg.Memory.Get(ctx, r.Path)
			if err != nil {
				return nil, err
			}
			if !s.holdsFacts(d, today) {
				continue
			}
			for _, l := range memory.FactLines(d.Body) {
				held = append(held, memory.SaidLine{Path: d.Path, Line: l})
			}
		}
	}
	pairs, err := memory.SaidPairs(ctx, s.cfg.Embedder, added, held)
	if err != nil {
		return nil, err
	}
	var out []saidLine
	for _, p := range pairs {
		out = append(out, saidLine{p.Path, clipLine(p.Line)})
	}
	return out, nil
}

func clipLine(l string) string {
	if r := []rune(l); len(r) > saidLineChars {
		return string(r[:saidLineChars]) + "…"
	}
	return l
}
