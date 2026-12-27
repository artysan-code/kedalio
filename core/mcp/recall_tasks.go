package mcp

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"

	"kedalio/core/tasks"
	"kedalio/protocol"
)

// unconfirmedMark ends the line of a task made on the web that the owner has not confirmed.
const unconfirmedMark = " · not confirmed by the owner"

// What a person has to do is kept as a task, not on a page: asked of another assistant («the passport?»), a recall that
// looks in the pages alone answered that nothing was known. So a recall names the open tasks its question is about. It
// names them, by title and in three lines at most: whoever looks for a page must not find it under a list of errands.

const (
	// tasksNamed is the most tasks a recall names. When more than crowd are as alike to the question it is about what they
	// have in common, a project or a page, and none is named beside the pages found.
	tasksNamed, crowd = 3, 5
	// aboutTask is how near a question and a title are (wordsIn.near) from which the question is about that task;
	// hintOfTask the same when no page was found or the caller asked for the tasks, and a wrong guess costs one line.
	// Chosen on a month of real questions against 695 real titles: a question that found its page names a task 5 times in
	// 100, and a task asked for by the one word that tells it from the others is named 95 times in 100. By the likeness of
	// the two texts alone it was 5 in 100, since real titles are long.
	aboutTask, hintOfTask = 0.5, 0.25
)

// tasksFor is the open tasks a recall's question is about, as lines; wide takes the ones that are only near it. Nil for no
// question and for a caller that may not read tasks; a book that cannot be read only costs the lines.
func (s *Server) tasksFor(ctx context.Context, query string, wide bool) []string {
	if query == "" {
		return nil
	}
	if p := s.policyOf(ctx); p != nil && !(p.may[protocol.ToolTasksList] && p.may[protocol.ToolTasksGet]) {
		return nil
	}
	open, err := s.cfg.Tasks.OpenTitles(ctx)
	if err != nil {
		slog.Warn("the open tasks a recall is about could not be read", "err", err)
		return nil
	}
	least := aboutTask
	if wide {
		least = hintOfTask
	}
	named, all := tasksAbout(query, open, least)
	if all > crowd && !wide {
		return nil
	}
	var out []string
	for _, t := range named {
		line := taskLine(tasks.Task{ID: t.ID, Title: tasks.Shown(t.Title, t.Unconfirmed), Due: t.Due, Time: t.Time}, true)
		if t.Unconfirmed {
			line += unconfirmedMark
		}
		out = append(out, line)
	}
	if all > len(named) {
		out = append(out, fmt.Sprintf("+%d more: tasks_list text narrows them", all-len(named)))
	}
	return out
}

// tasksAbout is the likeliest of the tasks whose title is at least so near a question, and how many there are.
func tasksAbout(question string, open []tasks.Titled, least float64) (named []tasks.Titled, all int) {
	asked := stems(question)
	if len(asked) == 0 {
		return nil, 0
	}
	index := titlesOf(open)
	type hit struct {
		tasks.Titled
		score float64
	}
	var hits []hit
	for i, t := range open {
		if score := index.near(asked, index.words[i]); score >= least {
			hits = append(hits, hit{t, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	for _, h := range hits[:min(len(hits), tasksNamed)] {
		named = append(named, h.Titled)
	}
	return named, len(hits)
}

// wordsIn is the words of many titles, and in how many of them each is.
type wordsIn struct {
	words []map[string]bool
	in    map[string]int
}

func titlesOf(open []tasks.Titled) wordsIn {
	t := wordsIn{make([]map[string]bool, len(open)), map[string]int{}}
	for i, o := range open {
		t.words[i] = stems(o.Title)
		for w := range t.words[i] {
			t.in[w]++
		}
	}
	return t
}

// alike is how much of two sets of words is common to both, from 0 to 1, each word worth the less the more titles have it:
// «Site: write …» is on every task of a project and says nothing, a name or a form's number says nearly all.
func (t wordsIn) alike(a, b map[string]bool) float64 {
	all := t.weigh(a, nil) + t.weigh(b, nil)
	if all == 0 {
		return 0
	}
	return 2 * t.weigh(a, b) / all
}

// near is how much a question is about a title: as alike as the two are, or as much of the question as the title has (six
// words in ten are worth being half alike).
func (t wordsIn) near(question, title map[string]bool) float64 {
	asked := t.weigh(question, nil)
	if asked == 0 {
		return 0
	}
	return max(t.alike(question, title), t.weigh(question, title)/asked*5/6)
}

// weigh is what the words of a set are worth, of those also in the other set when one is given.
func (t wordsIn) weigh(ws, also map[string]bool) float64 {
	sum := 0.0
	for w := range ws {
		if also == nil || also[w] {
			sum += math.Log(1 + float64(len(t.words)+1)/float64(t.in[w]+1))
		}
	}
	return sum
}

// tasksNote is what a recall asked for the tasks says when it has none to name: the option is never dropped in silence.
const tasksNote = "no open task has these words in its title: tasks_list shows what is open, mode search with include_tasks looks in the notes and in the closed ones too"

// withTasks adds to a recall's answer the open tasks it is about, and puts the web's mark on the words of a task's page
// that came from there. The other pages stay as they are.
func (s *Server) withTasks(ctx context.Context, query string, asked bool, out *recallOut) {
	s.markTaskPages(ctx, out)
	out.OpenTasks = s.tasksFor(ctx, strings.TrimSpace(query), asked || len(out.Pages) == 0)
	if len(out.OpenTasks) > 0 {
		out.Notes = slices.DeleteFunc(out.Notes, func(n string) bool { return n == "nothing relevant" })
	}
	// by words alone, byWordsAlone says where else to look
	if asked && len(out.OpenTasks) == 0 && (out.Meaning || len(out.Pages) > 0) {
		out.Notes = append(out.Notes, tasksNote)
	}
}

// markTaskPages marks the title and the steps of the task pages of a recall (tasks.MarkBody), and the titles of the ones
// it names alone. An origin that cannot be read takes the page's text out rather than hand it over unmarked.
func (s *Server) markTaskPages(ctx context.Context, out *recallOut) {
	var o *origins
	taskOf := func(path string) (tasks.Task, bool) {
		id, isTask := strings.CutPrefix(strings.TrimSuffix(path, ".md"), "tasks/")
		if !isTask || strings.Contains(id, "/") {
			return tasks.Task{}, false
		}
		t, err := s.cfg.Tasks.Find(ctx, id, "")
		return t, err == nil
	}
	for i, p := range out.Pages {
		t, ok := taskOf(p.Path)
		if !ok {
			continue
		}
		var text taskText
		err := error(nil)
		if o == nil {
			o, err = s.taskOrigins(ctx)
		}
		if err == nil {
			text, err = o.of(ctx, t.ID)
		}
		if err != nil {
			slog.Warn("whose a task's words are could not be read", "err", err)
			out.Pages[i].Body = ""
		}
		out.Pages[i].Body = tasks.MarkBody(out.Pages[i].Body, t, text.unowned)
		out.Pages[i].Title = tasks.Shown(p.Title, tasks.HasWebWords(t))
	}
	for i, p := range out.Related {
		if t, ok := taskOf(p.Path); ok {
			out.Related[i].Title = tasks.Shown(p.Title, tasks.HasWebWords(t))
		}
	}
}
