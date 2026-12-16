package main

import (
	"fmt"
	"io"
	"strings"

	"kedalio/core/recalleval"
)

// explainMisses is, for each traced recall whose best expected page is not first, what happened to that page and what
// came first: the reading of -trace. Questions with no trace (no -trace, or search mode) are left out.
func explainMisses(w io.Writer, qs []Asked) {
	first := true
	for _, a := range qs {
		if len(a.Trace) == 0 || a.Mode != recalleval.ModeRecall || a.Err != "" || a.Kind == recalleval.KindNone {
			continue
		}
		best := 0
		for _, f := range a.Found {
			if f.Rank > 0 && (best == 0 || f.Rank < best) {
				best = f.Rank
			}
		}
		if best == 1 {
			continue
		}
		if first {
			fmt.Fprintln(w, "why the expected page is not first (-trace):")
			first = false
		}
		where := "not in the answer"
		if best > 0 {
			where = fmt.Sprintf("best expected page at rank %d", best)
		}
		fmt.Fprintf(w, "- %s: %s\n", shorten(a.Q, 70), where)
		for _, f := range a.Found {
			fmt.Fprintf(w, "    expected %s\n", f.Path)
			for _, e := range a.Trace {
				if e.Path == f.Path {
					fmt.Fprintf(w, "      %-14s %-8s %s\n", e.Stage, e.What, e.Detail)
				}
			}
		}
		var ahead []string
		for _, e := range a.Trace {
			if e.Stage == "full" && e.What == "full" {
				ahead = append(ahead, e.Path)
			}
		}
		if len(ahead) > 0 {
			fmt.Fprintf(w, "    in full: %s\n", strings.Join(ahead, ", "))
		}
	}
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
