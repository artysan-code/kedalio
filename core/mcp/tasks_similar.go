package mcp

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/memory"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// A task that is there already is made again by an assistant that did not look (four times in nine, when it was asked
// for one that existed), and then only one of the two is closed. The save is never held up: its answer names the open
// tasks that look like the same work.

const (
	// sameWork is how alike two titles are from which they are taken for the same work.
	sameWork   = 0.6
	maxSimilar = 3
)

// savedTask is tasks_save's answer.
type savedTask struct {
	*tasks.SaveAnswer
	SimilarOpen []similarTask `json:"similar_open,omitempty"`
	SimilarHint string        `json:"similar_hint,omitempty"`
}

type similarTask struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty"`
	Due     string `json:"due,omitempty"`
}

// withSimilar adds to a save the open tasks that look like the one it added or closed. The task is saved by now: a list
// that cannot be read costs the notice and is never the call's error, which would have the task made a second time.
func (s *Server) withSimilar(ctx context.Context, a *tasks.SaveAnswer) any {
	if a.Added == "" && a.Done == "" {
		return a
	}
	open, err := s.cfg.Tasks.Query(ctx, tasks.Filter{Status: []tasks.Status{tasks.Todo, tasks.Doing, tasks.Waiting}})
	if err != nil {
		slog.Warn("the open tasks like a saved one could not be read", "err", err)
		return a
	}
	t := tasks.Task{ID: a.ID, Title: a.Title}
	if full, err := s.cfg.Tasks.Find(ctx, a.ID, ""); err == nil {
		t = full
	}
	out := savedTask{SaveAnswer: a, SimilarOpen: similarOpen(open, t)}
	switch {
	case len(out.SimilarOpen) == 0:
		return a
	case a.Done != "":
		out.SimilarHint = "still open and like the one you closed: close them too if the same work did them"
	default:
		out.SimilarHint = "open already and like the one you added: if it is the same work, put what is new on that one and set this one to dropped"
	}
	return out
}

// similarOpen is the tasks of open whose title says the same work as t's, the likeliest first. Titles are compared by
// their words, each worth the less the more of the tasks have it: «Site: write …» is on every task of a project and
// says nothing, a name or a form's number says nearly all. Two titles whose numbers differ are two of a series («phase 1»
// and «phase 2», the forms of June and of December), not the same work.
func similarOpen(open []tasks.Task, t tasks.Task) []similarTask {
	mine, numbers := memory.TitleWords(t.Title), numbersIn(t.Title)
	if len(mine) == 0 {
		return nil
	}
	in := map[string]int{}
	words := make([]map[string]bool, len(open))
	for i, o := range open {
		words[i] = memory.TitleWords(o.Title)
		for w := range words[i] {
			in[w]++
		}
	}
	weigh := func(ws map[string]bool, also map[string]bool) float64 {
		sum := 0.0
		for w := range ws {
			if also == nil || also[w] {
				sum += math.Log(1 + float64(len(open)+1)/float64(in[w]+1))
			}
		}
		return sum
	}
	type hit struct {
		similarTask
		score float64
	}
	var hits []hit
	for i, o := range open {
		if o.ID == t.ID || len(words[i]) == 0 || t.Parent != "" && (o.Parent == t.Parent || o.ID == t.Parent) || o.Parent == t.ID {
			continue
		}
		if theirs := numbersIn(o.Title); !contains(theirs, numbers) && !contains(numbers, theirs) {
			continue
		}
		both := weigh(mine, words[i])
		if score := 2 * both / (weigh(mine, nil) + weigh(words[i], nil)); score >= sameWork {
			hits = append(hits, hit{similarTask{o.ID, o.Title, o.Project, o.Due}, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	var out []similarTask
	for _, h := range hits[:min(len(hits), maxSimilar)] {
		out = append(out, h.similarTask)
	}
	return out
}

var digits = regexp.MustCompile(`\d+`)

func numbersIn(title string) []string { return digits.FindAllString(title, -1) }

// contains is whether all of some are in of.
func contains(of, some []string) bool {
	return !slices.ContainsFunc(some, func(n string) bool { return !slices.Contains(of, n) })
}

// foundNothing is tasks_list's answer to a text no task has.
type foundNothing struct {
	*tasks.ListAnswer
	Note string   `json:"note"`
	Open []string `json:"open"`
}

// openShown is how many open tasks an answer that found nothing names.
const openShown = 10

// withOpen adds to a list that found nothing by its text the open tasks there are under its other filters: the words are
// matched as they are written, and a task is often written in another language or in other words than it is asked for.
func (s *Server) withOpen(ctx context.Context, q protocol.TasksList, out any) (any, error) {
	l, ok := out.(*tasks.ListAnswer)
	if !ok || l.Count > 0 || strings.TrimSpace(q.Text) == "" {
		return out, nil
	}
	text := q.Text
	q.Text, q.Status, q.Group, q.Full, q.Notes = "", "", "", false, false
	open, err := s.cfg.Tasks.Search(ctx, q)
	if err != nil || open.Count == 0 {
		return out, err
	}
	var names []string
	for _, x := range open.Tasks[:min(len(open.Tasks), openShown)] {
		if t, ok := x.(tasks.ShortTask); ok {
			names = append(names, strings.TrimSpace(t.ID+" "+t.Title+" "+t.Due))
		}
	}
	if open.Count > len(names) {
		names = append(names, fmt.Sprintf("+%d more", open.Count-len(names)))
	}
	return foundNothing{l, "no task has «" + text + "» in its title or notes; words are matched as written, so it may be under another name or language. Open now:", names}, nil
}
