package memory

import (
	"context"
	"sort"
	"strings"

	"kedalio/core/memory/search"
)

// Said otherwise (the feature `otherwise`, mcp/otherwise.go): a line saved that says what a line the memory already holds
// says, with another number or date. The pieces here are pure or take the embedder: which lines are new, which are held,
// and which held lines the new ones contradict. The caller bounds the time; nothing here writes.

const (
	// SaidAdded is the most added lines of one write that are checked.
	SaidAdded = 5
	// SaidReported is the most held lines one write is told about.
	SaidReported = 3
	// saidTexts is the most lines embedded for one write, the added and the held together. They go to the model in
	// requests of saidChunk: the model answers in the order requests come, so a recall's question sent behind them waits
	// for one small request, never for the whole check (search.Lanes says why).
	saidTexts, saidChunk = 20, 4
)

// SaidLine is a held line and the page it is on.
type SaidLine struct {
	Path, Line string
}

// AddedFacts are the fact lines `after` has and `before` had not, in order, each once, at most max.
func AddedFacts(before, after string, max int) []string {
	had := map[string]bool{}
	for _, l := range FactLines(before) {
		had[l] = true
	}
	var out []string
	for _, l := range FactLines(after) {
		if had[l] {
			continue
		}
		had[l] = true
		if out = append(out, l); len(out) == max {
			break
		}
	}
	return out
}

// StayingFacts are the fact lines `after` has that `before` had too: a line the edit replaced is not one of them.
func StayingFacts(before, after string) []string {
	had := map[string]bool{}
	for _, l := range FactLines(before) {
		had[l] = true
	}
	var out []string
	for _, l := range FactLines(after) {
		if had[l] {
			out = append(out, l)
			had[l] = false
		}
	}
	return out
}

// saidText is what a line is embedded as: its words, without the stamp of the day it was said or the mark that it is
// inferred, and not longer than the conflicts job takes.
func saidText(l string) string {
	l = strings.TrimSpace(leadStamp.ReplaceAllString(stamp.ReplaceAllString(WithoutInferred(l), ""), ""))
	if r := []rune(l); len(r) > conflictLineRunes {
		l = string(r[:conflictLineRunes])
	}
	return l
}

// SaidPairs are the held lines that say what one of the added lines says (ConflictSimilarity, as the upkeep's conflicts)
// with another number or date, the strongest first, each line once, at most SaidReported. held is in the order of
// interest (the page's own lines, then the best page's) and is cut to what fits saidTexts; an embedder error is returned
// and means nothing is known.
func SaidPairs(ctx context.Context, e search.Embedder, added []string, held []SaidLine) ([]SaidLine, error) {
	if len(added) == 0 || len(held) == 0 {
		return nil, nil
	}
	added = added[:min(len(added), SaidAdded)]
	held = held[:min(len(held), saidTexts-len(added))]
	texts := make([]string, 0, len(added)+len(held))
	for _, l := range added {
		texts = append(texts, saidText(l))
	}
	for _, h := range held {
		texts = append(texts, saidText(h.Line))
	}
	var vecs [][]float32
	for i := 0; i < len(texts); i += saidChunk {
		part, err := e.Embed(ctx, texts[i:min(len(texts), i+saidChunk)])
		if err != nil {
			return nil, err
		}
		if len(part) != min(len(texts), i+saidChunk)-i {
			return nil, nil
		}
		vecs = append(vecs, part...)
	}
	for i := range vecs {
		vecs[i] = search.Normalize(vecs[i])
	}
	type hit struct {
		SaidLine
		sim float64
	}
	var hits []hit
	for j, h := range held {
		best := 0.0
		for i, a := range added {
			if sim := float64(search.Dot(vecs[i], vecs[len(added)+j])); sim >= ConflictSimilarity && sim > best && DiffersInNumber(h.Line, a) {
				best = sim
			}
		}
		if best > 0 {
			hits = append(hits, hit{h, best})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].sim > hits[j].sim })
	var out []SaidLine
	seen := map[SaidLine]bool{}
	for _, h := range hits {
		if !seen[h.SaidLine] && len(out) < SaidReported {
			seen[h.SaidLine] = true
			out = append(out, h.SaidLine)
		}
	}
	return out, nil
}
