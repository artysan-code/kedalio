package main

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"kedalio/core/memory"
	"kedalio/core/recalleval"
)

// askAll puts every question to the connector in the modes the run asks for.
func askAll(h http.Handler, qs []recalleval.Question, c config) []Asked {
	var out []Asked
	for _, q := range qs {
		for _, mode := range recalleval.Modes(q, c.mode) {
			a := ask(h, q, mode, c)
			a.Kind = q.Kind // an errored question has no Score to carry it
			out = append(out, a)
		}
	}
	return out
}

// SweepRow is one weight at one other value: the totals' change against the baseline, and how many answers (of
// questions asked) came out different, by the ranks of the expected pages or by the noise. A weight whose rows all
// change 0 moves no answer on this question set.
type SweepRow struct {
	Weight  string  `json:"weight"`
	Factor  float64 `json:"factor"`
	Value   float64 `json:"value"`
	HitRate float64 `json:"hit_rate_delta"`
	MRR     float64 `json:"mrr_delta"`
	Rank1   float64 `json:"rank1_delta"`
	Noise   int     `json:"noise_delta"`
	Changed int     `json:"changed"`
}

// 0 switches a weight off (the weights that are 1 or 0 are switches: ChildPrefer, HubFocus); the others tell a weight
// that matters from one that only sits there.
var sweepFactors = []float64{0, 0.5, 1.5}

// variant is a weight's value scaled by factor; a count stays a whole number and always moves by at least one.
func variant(v float64, count bool, factor float64) float64 {
	out := v * factor
	if !count {
		return out
	}
	if factor < 1 {
		out = math.Floor(out)
	} else {
		out = math.Ceil(out)
	}
	if out == v {
		out += math.Copysign(1, factor-1)
	}
	return max(out, 0)
}

// totalsOf scores a run's answers together (a sweep asks recall mode only).
func totalsOf(a []Asked) recalleval.Totals {
	o := make([]recalleval.Outcome, len(a))
	for i, x := range a {
		o[i] = x.Outcome
	}
	return recalleval.TotalsOf(o)
}

// sweepOnly narrows the sweep to these weights; nil (the CLI) sweeps them all. Only a test sets it, to keep the race run short.
var sweepOnly []string

// sweep runs the questions again with each weight of base scaled in turn (sweepFactors), through run, which reads *live: the handler
// holds a pointer to it, so the weights change without reopening the memory. *live is base again at the end.
func sweep(base memory.RecallWeights, live *memory.RecallWeights, run func() []Asked, baseline []Asked) []SweepRow {
	defer func() { *live = base }()
	want := totalsOf(baseline)
	var rows []SweepRow
	names := memory.WeightNames()
	if sweepOnly != nil {
		names = sweepOnly
	}
	for _, name := range names {
		field := reflect.ValueOf(base).FieldByName(name)
		count := field.Kind() == reflect.Int
		var cur float64
		if count {
			cur = float64(field.Int())
		} else {
			cur = field.Float()
		}
		for _, f := range sweepFactors {
			nv := variant(cur, count, f)
			w, err := base.With(map[string]float64{name: nv})
			if err != nil {
				continue
			}
			*live = w
			got := run()
			t := totalsOf(got)
			row := SweepRow{Weight: name, Factor: f, Value: nv,
				HitRate: t.HitRate - want.HitRate, MRR: t.MRR - want.MRR,
				Rank1: t.Rank1Share - want.Rank1Share, Noise: t.Noise - want.Noise}
			for i := range got {
				if i >= len(baseline) || !sameAnswer(got[i].Outcome, baseline[i].Outcome) {
					row.Changed++
				}
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func sameAnswer(a, b recalleval.Outcome) bool {
	return a.Err == b.Err && slices.Equal(a.Noise, b.Noise) && reflect.DeepEqual(a.Found, b.Found)
}

func formatWeights(w map[string]float64) string {
	names := make([]string, 0, len(w))
	for n := range w {
		names = append(names, n)
	}
	slices.Sort(names)
	for i, n := range names {
		names[i] = fmt.Sprintf("%s=%g", n, w[n])
	}
	return strings.Join(names, ", ")
}

// sweepSummary prints one line per weight and value, then the weights that moved no answer at either value.
func sweepSummary(w io.Writer, rows []SweepRow) {
	fmt.Fprintf(w, "%-15s %8s %9s %8s %9s %6s %8s\n", "weight", "value", "hit rate", "MRR", "rank-1", "noise", "changed")
	moved := map[string]bool{}
	var order []string
	for _, r := range rows {
		if _, seen := moved[r.Weight]; !seen {
			order = append(order, r.Weight)
			moved[r.Weight] = false
		}
		if r.Changed > 0 {
			moved[r.Weight] = true
		}
		fmt.Fprintf(w, "%-15s %8.3g %+8.1f%% %+8.3f %+8.1f%% %+6d %8d\n",
			r.Weight, r.Value, r.HitRate*100, r.MRR, r.Rank1*100, r.Noise, r.Changed)
	}
	var still []string
	for _, n := range order {
		if !moved[n] {
			still = append(still, n)
		}
	}
	if len(still) == 0 {
		fmt.Fprintln(w, "every weight moved some answer")
		return
	}
	fmt.Fprintf(w, "no answer moved at any of x%v: %s\n", sweepFactors, strings.Join(still, ", "))
}
