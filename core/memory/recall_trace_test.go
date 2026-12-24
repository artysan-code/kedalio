package memory

import (
	"slices"
	"strings"
	"testing"
)

// tracedPaths is the paths a trace says something about, at the given stage and outcome.
func tracedPaths(tr *RecallTrace, stage, what string) []string {
	var out []string
	for _, e := range tr.Events {
		if e.Stage == stage && e.What == what {
			out = append(out, e.Path)
		}
	}
	return out
}

func TestRecallTraceSaysWhichPagesCameInInFullAndInTheRanking(t *testing.T) {
	s, ix := brain(t)
	tr := &RecallTrace{}
	a := recall(t, s, ix, "tabletop", RecallOptions{Trace: tr})
	var full, near []string
	for _, p := range a.Pages {
		if p.Near {
			near = append(near, p.Path)
		} else {
			full = append(full, p.Path)
		}
	}
	if got := tracedPaths(tr, "full", "full"); !slices.Equal(got, full) {
		t.Errorf("traced in full %v, the answer has %v", got, full)
	}
	if got := tracedPaths(tr, "near", "near"); !slices.Equal(got, near) || len(near) == 0 {
		t.Errorf("traced with a passage %v, the answer has %v", got, near)
	}
	if got := tracedPaths(tr, "rank", "ranked"); len(got) == 0 || got[0] != full[0] {
		t.Errorf("traced ranking %v does not start with the first page %s", got, full[0])
	}
	if len(tracedPaths(tr, "search", "seed")) == 0 {
		t.Error("no seed traced")
	}
}

func TestRecallTraceSaysWhyAPageWentWhenAStageDroppedIt(t *testing.T) {
	s, ix := recallStore(t)
	write(t, s, "notes/full.md", pageOf("Pricing decision", "The pricing decision for the studio: a flat monthly fee."))
	write(t, s, "notes/part.md", pageOf("Meeting", "A list of things; pricing came up once."))
	tr := &RecallTrace{}
	recall(t, s, ix, "pricing decision studio flat fee", RecallOptions{Trace: tr})
	var dropped []string
	for _, e := range tr.Events {
		if e.What == "dropped" && strings.HasPrefix(e.Stage, "prune") {
			dropped = append(dropped, e.Path)
		}
	}
	if !slices.Contains(dropped, "notes/part.md") {
		t.Errorf("the page that holds only part of the words is not traced as dropped: %+v", tr.Events)
	}
}

func TestRecallWithoutATraceAnswersTheSameAsWithOne(t *testing.T) {
	s, ix := brain(t)
	plain := shown(recall(t, s, ix, "tabletop", RecallOptions{}))
	traced := shown(recall(t, s, ix, "tabletop", RecallOptions{Trace: &RecallTrace{}}))
	if !slices.Equal(plain, traced) {
		t.Errorf("a trace changed the answer: %v vs %v", plain, traced)
	}
	var none *RecallTrace
	none.add("x", "y", "z", "nil trace is a no-op")
}
