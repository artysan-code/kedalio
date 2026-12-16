package memory

import (
	"fmt"
	"sort"
)

// A RecallTrace says, for one recall, why each page came in or stayed out: the seeds the search gave and the stage that
// dropped or added one, the order the ranking gave, and why a page was or was not shown in full or as a line. The
// recall evaluation asks for it (docs/recall-eval.md); the connector never does, so a normal recall pays nothing:
// every method is a no-op on a nil trace.
type RecallTrace struct {
	Events []TraceEvent `json:"events"`
}

// TraceEvent is one thing that happened to one page in one stage of recall.
type TraceEvent struct {
	// Stage is where it happened: search, name, prune, focus, lift, window, rank, full, related.
	Stage string `json:"stage"`
	Path  string `json:"path"`
	// What is the outcome: seed, dropped, added, changed, ranked, full, related, skipped, stopped.
	What   string `json:"what"`
	Detail string `json:"detail,omitempty"`
}

// traceMax bounds a trace (events past it are dropped, so the late stages go first); traceRank is how many of the ranking's
// best pages it lists.
const (
	traceMax  = 400
	traceRank = 30
)

func (t *RecallTrace) add(stage, path, what, detail string, args ...any) {
	if t == nil || len(t.Events) >= traceMax {
		return
	}
	if len(args) > 0 {
		detail = fmt.Sprintf(detail, args...)
	}
	t.Events = append(t.Events, TraceEvent{Stage: stage, Path: path, What: what, Detail: detail})
}

// seedWeights is a copy of the seeds' weights, taken before a stage so the trace can say what the stage changed.
func (run *recallRun) seedWeights() map[int]float64 {
	if run.opts.Trace == nil {
		return nil
	}
	out := make(map[int]float64, len(run.seeds.w))
	for i, w := range run.seeds.w {
		out[i] = w
	}
	return out
}

// traceSeeds records the seeds a stage dropped or added since before was taken.
func (run *recallRun) traceSeeds(stage string, before map[int]float64) {
	t := run.opts.Trace
	if t == nil {
		return
	}
	var gone, added []int
	for i := range before {
		if !run.seeds.has(i) {
			gone = append(gone, i)
		}
	}
	var changed []int
	for _, i := range run.seeds.keys {
		if w, ok := before[i]; !ok {
			added = append(added, i)
		} else if w != run.seeds.w[i] {
			changed = append(changed, i)
		}
	}
	sort.Ints(changed)
	sort.Ints(gone)
	sort.Ints(added)
	for _, i := range gone {
		t.add(stage, run.g.nodes[i], "dropped", "seed weight %.2f", before[i])
	}
	for _, i := range added {
		t.add(stage, run.g.nodes[i], "added", "seed weight %.2f", run.seeds.w[i])
	}
	for _, i := range changed {
		t.add(stage, run.g.nodes[i], "changed", "seed weight %.2f to %.2f", before[i], run.seeds.w[i])
	}
}

// traceRanking records the best pages of the ranking, in order, with the activation each ended with and the score the
// order was taken on.
func (run *recallRun) traceRanking(order []int, act []float64) {
	t := run.opts.Trace
	if t == nil {
		return
	}
	for k, i := range order {
		if k >= traceRank {
			break
		}
		detail := fmt.Sprintf("position %d, activation %.4f", k+1, act[i])
		if run.seeds.has(i) {
			detail += fmt.Sprintf(", seed %.2f", run.seeds.w[i])
		}
		if i == run.pinned {
			detail += ", named by the question"
		}
		t.add("rank", run.g.nodes[i], "ranked", "%s", detail)
	}
}
