package main

import (
	"bytes"
	"strings"
	"testing"
)

const fictionalMemory = "../../recalleval/testdata"

// TestFictionalMemoryRecallStaysAboveItsFloor is the one check of recall's quality that CI runs: the made-up memory of
// alice (core/recalleval/testdata) asked 53 questions (and 4 that have no answer, totalled apart) with words only, so the result is the same on every machine.
// Measured when it was written (clock pinned by -testdata):
//
//	recall: hit rate 82.0%, MRR 0.687, rank-1 59.6%, noise 2
//	search: hit rate 85.2%, MRR 0.765, rank-1 67.3%, noise 4
//
// (the 44 questions without a kind alone gave 84.6% / 0.693 and 88.5% / 0.791 before the eight of kind update and time
// were added)
//
// The floors sit about five points below. A change that lowers recall under them is a regression, or a trade that
// deserves a look at the per-question ranks (-json) before the floor is moved; raise the floors when recall gets better.
func TestFictionalMemoryRecallStaysAboveItsFloor(t *testing.T) {
	_, res, _ := evalRun(t, "-testdata", fictionalMemory)
	floors := map[string]struct {
		hit, mrr, rank1 float64
		noise           int
	}{
		"recall": {0.78, 0.60, 0.48, 3},
		"search": {0.82, 0.73, 0.65, 5},
	}
	for mode, f := range floors {
		got := res.Totals[mode]
		if got.Count != 53 || got.Errors != 0 {
			t.Errorf("%s: %d questions, %d errors", mode, got.Count, got.Errors)
		}
		if got.HitRate < f.hit || got.MRR < f.mrr || got.Rank1Share < f.rank1 || got.Noise > f.noise {
			t.Errorf("%s fell under its floor: hit %.3f (min %.2f), MRR %.3f (min %.2f), rank-1 %.3f (min %.2f), noise %d (max %d)",
				mode, got.HitRate, f.hit, got.MRR, f.mrr, got.Rank1Share, f.rank1, got.Noise, f.noise)
		}
	}
}

// TestFictionalMemoryReportsTotalsPerKind checks that the kinds are totalled and that kind none stays out of the
// totals above. Today recall wrongly answers one of the four questions that have no answer and search three (the
// nearest fallback is not counted): that weakness is why they are in the set, so only the counts are checked here.
func TestFictionalMemoryReportsTotalsPerKind(t *testing.T) {
	_, res, _ := evalRun(t, "-testdata", fictionalMemory)
	for _, mode := range []string{"recall", "search"} {
		for _, k := range []string{"update", "time"} {
			wantCount := map[string]int{"update": 5, "time": 4}
			if got := res.Kinds[k][mode]; got.Count != wantCount[k] || got.Errors != 0 || got.HitRate < 0.5 {
				t.Errorf("%s %s: %+v", k, mode, got)
			}
		}
		if got := res.None[mode]; got.Count != 4 || got.Errors != 0 || got.Passed+got.Answered != 4 {
			t.Errorf("none %s: %+v", mode, got)
		}
	}
}

func TestWeightsFlagOverridesAndRefusesAWrongName(t *testing.T) {
	_, base, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall")
	_, same, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall", "-weights", "Damping=0.4,FullMax=4")
	if same.Totals["recall"] != base.Totals["recall"] || same.Weights["FullMax"] != 4 {
		t.Errorf("the defaults spelled out changed the totals: %+v vs %+v", same.Totals, base.Totals)
	}
	_, one, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall", "-weights", "FullMax=1,RelatedMax=0")
	if one.Totals["recall"] == base.Totals["recall"] {
		t.Error("one page in full and no related page left the totals as they were")
	}
	for _, bad := range []string{"Nope=1", "Seeds=1.5", "Damping"} {
		if err := run([]string{"-testdata", fictionalMemory, "-weights", bad}, &bytes.Buffer{}); err == nil {
			t.Errorf("-weights %s was accepted", bad)
		}
	}
}

func TestSweepReportsEveryWeightAtThreeValuesAndRestoresThem(t *testing.T) {
	// two weights known to move answers: the whole set x3 under -race takes minutes
	prev := sweepOnly
	sweepOnly = []string{"Damping", "Strong"}
	t.Cleanup(func() { sweepOnly = prev })
	out, res, _ := evalRun(t, "-testdata", fictionalMemory, "-sweep")
	if len(res.Sweep) != 3*len(sweepOnly) {
		t.Fatalf("%d rows for %d weights", len(res.Sweep), len(sweepOnly))
	}
	moved := 0
	for _, r := range res.Sweep {
		if r.Changed > 0 {
			moved++
		}
	}
	if moved == 0 {
		t.Error("no weight moved any answer: the sweep is not reaching the weights")
	}
	// the baseline of the sweep is the plain run's
	_, plain, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall")
	if res.Totals["recall"] != plain.Totals["recall"] || len(res.Totals) != 1 {
		t.Errorf("sweep baseline %+v, plain %+v", res.Totals, plain.Totals)
	}
	if !strings.Contains(out, "Damping") || !strings.Contains(out, "changed") {
		t.Errorf("summary:\n%s", out)
	}
}
