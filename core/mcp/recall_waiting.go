package mcp

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"kedalio/core/clip"
	"kedalio/core/memory"
)

// The inbox is never a page of a pack: whole, it was noise in a full memory. But what was said a minute ago is often
// only there, so the entries that match the question are answered apart, marked as not sorted yet.

const (
	maxWaiting   = 3
	waitingChars = 300
)

// waitingOut is one inbox entry that matches the question; From only when a cloud client or an ingest token left it.
type waitingOut struct {
	Day  string `json:"day"`
	Text string `json:"text"`
	From string `json:"from,omitempty"`
}

// addWaiting puts on a recall's answer the inbox entries that match the question, or, on an answer with nothing at
// all, how many wait. It costs one page read.
func (s *Server) addWaiting(ctx context.Context, query string, out *recallOut) error {
	entries, _, err := s.inboxEntries(ctx)
	if err != nil || len(entries) == 0 {
		return err
	}
	type match struct {
		held, at int
		e        inboxEntry
	}
	var found []match
	if terms := memory.QuestionTerms(query); len(terms) > 0 {
		// beside pages an entry must be about the question (half its terms); alone, one term is worth showing
		need := 1
		if len(out.Pages) > 0 {
			need = (len(terms) + 1) / 2
		}
		for i, e := range entries {
			if n := memory.Holds(e.text, terms); n >= need {
				found = append(found, match{n, i, e})
			}
		}
	}
	slices.SortFunc(found, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.held, a.held), cmp.Compare(b.e.day, a.e.day), cmp.Compare(b.at, a.at))
	})
	for _, m := range found[:min(len(found), maxWaiting)] {
		out.Waiting = append(out.Waiting, waitingOut{m.e.day, clip.Words(m.e.text, waitingChars), m.e.from})
	}
	switch {
	case len(out.Waiting) > 0:
		// the pages' floor found nothing, the answer is not nothing
		out.Notes = slices.DeleteFunc(out.Notes, func(n string) bool { return n == "nothing relevant" })
		out.Notes = append(out.Notes, "waiting: said, but not sorted into a page yet; one with from is not confirmed by the owner")
	case len(out.Pages)+len(out.Documents)+len(out.Related)+len(out.Nearest) == 0:
		out.Notes = append(out.Notes, "entries waiting in the inbox, not sorted into a page yet: "+strconv.Itoa(len(entries))+
			"; memory_read "+s.areas.Inbox+"/inbox.md has them")
	}
	return nil
}
