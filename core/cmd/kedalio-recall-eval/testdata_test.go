package main

import (
	"bytes"
	"strings"
	"testing"
)

const fictionalMemory = "../../recalleval/testdata"

// TestFictionalMemoryRecallStaysAboveItsFloor is the one check of recall's quality that CI runs: the made-up memory of
// alice (core/recalleval/testdata) asked 59 questions (and 4 that have no answer, totalled apart) with words only, so the result is the same on every machine.
// Measured when it was written (clock pinned by -testdata):
//
//	recall: hit rate 91.2%, MRR 0.789, rank-1 67.8%, noise 3 (83.8%, 0.730, 64.4% and 2 before 2026-12-24)
//	search: hit rate 88.2%, MRR 0.801, rank-1 69.5%, noise 5 (86.8%, 0.773, 67.8% and 4 before the word forms)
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
		"recall": {0.86, 0.73, 0.62, 4},
		"search": {0.83, 0.75, 0.64, 6},
	}
	for mode, f := range floors {
		got := res.Totals[mode]
		if got.Count != 59 || got.Errors != 0 {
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
	_, same, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall", "-weights", "Damping=0.4,FullMax=1")
	if same.Totals["recall"] != base.Totals["recall"] || same.Weights["FullMax"] != 1 {
		t.Errorf("the defaults spelled out changed the totals: %+v vs %+v", same.Totals, base.Totals)
	}
	_, one, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall", "-weights", "PassageMax=0,RelatedMax=0")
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

// -trace only adds: the totals are those of a run without it, recall's questions carry their events and search's none,
// and the summary explains the questions whose expected page is not first.
func TestTraceFlagExplainsWithoutChangingTheAnswers(t *testing.T) {
	_, base, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "both")
	out, traced, raw := evalRun(t, "-testdata", fictionalMemory, "-mode", "both", "-trace")
	if traced.Totals["recall"] != base.Totals["recall"] || traced.Totals["search"] != base.Totals["search"] {
		t.Errorf("-trace changed the totals: %+v vs %+v", traced.Totals, base.Totals)
	}
	withEvents := 0
	for _, q := range traced.Questions {
		if q.Mode == "search" && len(q.Trace) > 0 {
			t.Errorf("a search question carries a trace: %s", q.Q)
		}
		if q.Mode == "recall" && len(q.Trace) > 0 {
			withEvents++
		}
	}
	if withEvents == 0 {
		t.Error("no recall question carries events")
	}
	if !strings.Contains(string(raw), `"stage": "rank"`) {
		t.Error("the JSON has no ranking events")
	}
	if !strings.Contains(out, "why the expected page is not first") {
		t.Errorf("the summary explains nothing:\n%s", out)
	}
	_, second, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "both", "-trace")
	if len(second.Questions) != len(traced.Questions) || len(second.Questions[0].Trace) != len(traced.Questions[0].Trace) {
		t.Error("two traced runs differ")
	}
}

// The weights of the final order, pinned on a question they move: with the old title bonus and no seed boost a hub that
// many found pages link to passes the page the question is about; with the defaults it does not.
func TestFinalOrderWeightsPutTheAskedPageAheadOfItsHub(t *testing.T) {
	rank := func(res Result, q string) int {
		for _, a := range res.Questions {
			if a.Mode == "recall" && a.Q == q && len(a.Found) > 0 {
				return a.Found[0].Rank
			}
		}
		t.Fatalf("no recall answer for %q", q)
		return 0
	}
	_, now, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall")
	_, old, _ := evalRun(t, "-testdata", fictionalMemory, "-mode", "recall", "-weights", "TitleBonus=0.3,SeedBoost=0")
	for q, want := range map[string][2]int{"goals for this year": {1, 2}} {
		if got := [2]int{rank(now, q), rank(old, q)}; got != want {
			t.Errorf("%q: rank with the defaults and with the old weights %v, want %v", q, got, want)
		}
	}
}
