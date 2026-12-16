package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"kedalio/core/memory"
	"kedalio/protocol"
)

// authorRun is consecutive lines of a page that came in the same revision, as memory_read authors gives them.
type authorRun struct {
	Text  string `json:"text"` // the first words of the run
	Lines int    `json:"lines"`
	By    string `json:"by,omitempty"`
	Day   string `json:"day,omitempty"`
	Rev   int    `json:"rev,omitempty"`
	// Path is the page the revision belongs to, when the lines are from before a move.
	Path string `json:"path,omitempty"`
	// UnknownBefore is the day from which the run is known: what the older revisions held cannot be read.
	UnknownBefore string `json:"unknown_before,omitempty"`
}

// runWords is how many words of a run's first line the answer shows.
const runWords = 8

func firstWords(s string) string {
	w := strings.Fields(s)
	if len(w) <= runWords {
		return strings.Join(w, " ")
	}
	return strings.Join(w[:runWords], " ") + "…"
}

// authorRuns groups lines that share a revision (or the unknown day) into runs, in page order.
func (s *Server) authorRuns(lines []memory.LineAuthor) []authorRun {
	var runs []authorRun
	for _, l := range lines {
		r := authorRun{Text: firstWords(l.Text), Lines: 1, Path: l.Path}
		if l.Unknown {
			r.UnknownBefore = l.Day
		} else {
			r.By, r.Day, r.Rev = l.By, l.Day, l.Rev
			if memory.OwnerAuthor(l.By, s.cfg.By) {
				r.By = "owner"
			}
		}
		if n := len(runs); n > 0 {
			last := &runs[n-1]
			if last.By == r.By && last.Day == r.Day && last.Rev == r.Rev && last.Path == r.Path && last.UnknownBefore == r.UnknownBefore {
				last.Lines++
				continue
			}
		}
		runs = append(runs, r)
	}
	return runs
}

// readAuthors answers memory_read authors: who wrote each line of the page as it is, from its revisions. It reads the
// same history as memory_read history, for whoever may read the page, and keeps no text of the page beyond the first
// words of each run, which max_chars caps as it caps a body.
func (s *Server) readAuthors(ctx context.Context, a protocol.MemoryRead, path string) (any, error) {
	d, err := s.find(ctx, path)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, clientErrorf("no document %s: search for it with memory_recall, or list a folder with memory_list", path)
	}
	res, err := s.cfg.Memory.LineAuthors(ctx, d.Path)
	if err != nil {
		return nil, err
	}
	runs := s.authorRuns(res.Lines)
	room := readBudget
	if a.MaxChars != nil {
		room = max(*a.MaxChars, 0)
	}
	out := map[string]any{"path": d.Path, "rev": d.Rev, "revisions_compared": res.Compared}
	if room > 0 {
		used, n := 0, 0
		for ; n < len(runs); n++ {
			b, _ := json.Marshal(runs[n])
			if used += len(b); used > room && n > 0 {
				break
			}
		}
		if n < len(runs) {
			out["truncated"] = fmt.Sprintf("%d more runs of lines: memory_read again with max_chars 0 for all of them", len(runs)-n)
			runs = runs[:n]
		}
	}
	out["authors"] = runs
	var notes []string
	if res.More {
		notes = append(notes, fmt.Sprintf("only the last %d revisions were compared: older lines show as unknown_before", memory.AuthorsMaxRevisions))
	}
	if res.MovedFrom != "" {
		notes = append(notes, "the page was moved from "+res.MovedFrom+": its history there is followed")
	}
	if res.StartsAtMove {
		notes = append(notes, "the page was moved and its old path could not be told for certain: the history starts at the move")
	}
	if len(notes) > 0 {
		out["note"] = strings.Join(notes, "; ")
	}
	return out, nil
}
