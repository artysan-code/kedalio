package mcp

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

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
	open, err := s.cfg.Tasks.OpenTitles(ctx)
	if err != nil {
		slog.Warn("the open tasks like a saved one could not be read", "err", err)
		return a
	}
	t := tasks.Titled{ID: a.ID, Title: a.Title}
	if full, err := s.cfg.Tasks.Find(ctx, a.ID, ""); err == nil {
		t.Parent = full.Parent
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

// similarOpen is the tasks of open whose title says the same work as t's, the likeliest first. Two titles whose numbers
// differ are two of a series («phase 1» and «phase 2», the forms of June and of December), not the same work; nor are
// two parts of one task.
func similarOpen(open []tasks.Titled, t tasks.Titled) []similarTask {
	mine, numbers := stems(t.Title), numbersIn(t.Title)
	near := titlesOf(open)
	type hit struct {
		similarTask
		score float64
	}
	var hits []hit
	for i, o := range open {
		// one made on the web and not confirmed is not named: putting something on it would confirm it
		if o.Unconfirmed || o.ID == t.ID || t.Parent != "" && (o.Parent == t.Parent || o.ID == t.Parent) || o.Parent == t.ID {
			continue
		}
		if theirs := numbersIn(o.Title); !contains(theirs, numbers) && !contains(numbers, theirs) {
			continue
		}
		if score := near.alike(mine, near.words[i]); score >= sameWork {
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

// foundNothing is tasks_list's answer to a text no task has, or to a project that is not there.
type foundNothing struct {
	*tasks.ListAnswer
	Note string   `json:"note"`
	Open []string `json:"open,omitempty"`
}

// noProject says that a list is empty because the project is not one, which «0» did not.
func noProject(l *tasks.ListAnswer, name string, fits []string) foundNothing {
	note := "no project is called «" + name + "»: projects_link op list has them all"
	if len(fits) > 1 {
		note = "«" + name + "» may be " + strings.Join(fits, " or ") + ": ask with the whole name"
	}
	return foundNothing{ListAnswer: l, Note: note}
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
	titles, err := s.cfg.Tasks.OpenTitles(ctx)
	if err != nil {
		return out, err
	}
	waits := map[string]bool{}
	for _, t := range titles {
		waits[t.ID] = t.Unconfirmed
	}
	var names []string
	for _, x := range open.Tasks[:min(len(open.Tasks), openShown)] {
		if t, ok := x.(tasks.ShortTask); ok {
			line := strings.TrimSpace(t.ID + " " + t.Title + " " + t.Due)
			if waits[t.ID] {
				line += unconfirmedMark
			}
			names = append(names, line)
		}
	}
	if open.Count > len(names) {
		names = append(names, fmt.Sprintf("+%d more", open.Count-len(names)))
	}
	return foundNothing{l, "no task has «" + text + "» in its title or notes; words are matched as written, so it may be under another name or language. Open now:", names}, nil
}
