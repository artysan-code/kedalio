package mcp

import (
	"context"
	"errors"
	"time"

	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// memory_recall as_of (the feature asof): the memory as it was at the end of a past day. The same recall and search run
// over a snapshot (memory.AsOfCache) in place of the live store; a view is what one call reads.

// view is what a memory_recall call reads: the live memory, or the snapshot of a day.
type view struct {
	mem    *memory.Store
	idx    *search.Index
	emb    search.Embedder
	groups func(ctx context.Context) (map[string]string, error)
	book   *tasks.Book
	now    time.Time
	// asOf is the day and zone a snapshot stands for ("" for the live memory), and notes what the answer must say of it
	asOf  string
	notes []string
}

func (s *Server) liveView() view {
	return view{mem: s.cfg.Memory, idx: s.cfg.Search, emb: s.cfg.Embedder, groups: s.cfg.Tasks.TaskGroups, book: s.cfg.Tasks, now: s.cfg.Now}
}

// asOfNote is said in every answer of a past day: what the snapshot is and what it lacks.
const asOfNote = "the memory as it was at the end of that day, from saved revisions; search by words only, meaning-based search is not available for a past day; collection documents are not included; the ages of pages are approximate (taken from the saved revisions)"

// viewFor is the view a call reads. A past day is a snapshot held until the returned function is called.
func (s *Server) viewFor(ctx context.Context, a protocol.MemoryRecall) (view, func(), error) {
	if a.AsOf == "" {
		return s.liveView(), func() {}, nil
	}
	if s.cfg.AsOf == nil {
		return view{}, nil, refusal("as_of", "this core cannot read a past day", "leave it out")
	}
	if a.Version != "" {
		return view{}, nil, refusal("as_of", "version reads the documents of collections, which a past day does not include", "give one of them")
	}
	now := s.cfg.Now
	if now.IsZero() {
		now = time.Now()
	}
	snap, release, err := s.cfg.AsOf.Get(ctx, s.cfg.Memory, a.AsOf, s.zone, now)
	if err != nil {
		var bad memory.ErrAsOfDay
		if errors.As(err, &bad) {
			return view{}, nil, refusal("as_of", bad.Error(), "give a day as YYYY-MM-DD, today or earlier")
		}
		return view{}, nil, err
	}
	v := s.liveView()
	v.mem, v.idx, v.emb = snap.Store, snap.Index, nil
	v.book = tasks.NewBook(snap.Store, snap.DB, s.cfg.Tasks.Me, s.cfg.Tasks.Zone, s.cfg.Tasks.By)
	v.groups = v.book.TaskGroups
	// the end of the day, so that "until" dates and "last week" count from it; today stays at the real time
	v.now = snap.End.Add(-time.Millisecond)
	if now.Before(v.now) {
		v.now = now
	}
	v.asOf = a.AsOf + " (" + s.zone.String() + ")"
	v.notes = []string{asOfNote}
	return v, release, nil
}

// nothingYet is the answer for a day before the first revision.
func (s *Server) nothingYet(a protocol.MemoryRecall) any {
	notes := []string{"nothing was kept yet on that day"}
	asOf := a.AsOf + " (" + s.zone.String() + ")"
	if a.Mode == "search" {
		return struct {
			Results []foundOut `json:"results"`
			Meaning bool       `json:"meaning"`
			AsOf    string     `json:"as_of"`
			Notes   []string   `json:"notes"`
		}{[]foundOut{}, false, asOf, notes}
	}
	return recallOut{Query: a.Query, Pages: []recallPageOut{}, Related: []recallRelatedOut{}, Documents: []recallDocOut{}, AsOf: asOf, Notes: notes}
}
