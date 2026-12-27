package mcp

import (
	"context"
	"slices"
	"strings"

	"kedalio/core/memory"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// Whose the words of a task are. A step is its words, not its line (tasks.StepKey): who wrote them first is who they are
// of, however the line is ticked, spaced or promoted later, until somebody writes other words.

// webChatAuthor is whether an author is a person in a web chat: a client whose name ends with where it runs.
func webChatAuthor(by string) bool {
	return strings.HasPrefix(by, "oauth:") && strings.HasSuffix(by, "]")
}

// notOwners is whether what an author writes is somebody else's than the owner's. With no assistant at home the web chats
// are the owner; a named token and any other author never are.
func (s *Server) notOwners(by string) bool {
	return !memory.OwnerAuthor(by, s.cfg.By) && by != upkeepAuthor && !(s.cfg.WebOnly && webChatAuthor(by))
}

// origins answers for the task pages of one request. Histories are read one page at a time and only of the pages somebody
// else wrote on at some time, which one query names: a list of hundreds of tasks reads no history but those.
type origins struct {
	s       *Server
	touched map[string]bool
	read    map[string]taskText
}

// taskText is who first wrote each step of one task page; nil when nobody but the owner ever wrote there.
type taskText struct {
	s     *Server
	first map[string]string
}

func (s *Server) taskOrigins(ctx context.Context) (*origins, error) {
	authors, err := s.cfg.Memory.AuthorsUnder(ctx, "tasks/")
	if err != nil {
		return nil, err
	}
	o := &origins{s: s, touched: map[string]bool{}, read: map[string]taskText{}}
	for path, by := range authors {
		o.touched[path] = slices.ContainsFunc(by, s.notOwners)
	}
	return o, nil
}

func (o *origins) of(ctx context.Context, id string) (taskText, error) {
	path := "tasks/" + id + ".md"
	if t, ok := o.read[path]; ok || !o.touched[path] {
		return t, nil
	}
	first, err := o.s.cfg.Memory.FirstAuthors(ctx, path, tasks.StepKey)
	if err != nil {
		return taskText{}, err
	}
	t := taskText{o.s, first}
	o.read[path] = t
	return t, nil
}

// web is whether words the page holds are the web's. The ones with no author to name are, on a page others wrote on.
func (t taskText) web(words string) bool {
	by, known := t.first[tasks.StepKey(words)]
	return known && (by == "" || t.s.notOwners(by))
}

// unowned is web for words that may be cut: what is not found on a page others wrote on is not known to be the owner's.
func (t taskText) unowned(words string) bool {
	if t.first == nil {
		return false
	}
	by, known := t.first[tasks.StepKey(words)]
	return !known || by == "" || t.s.notOwners(by)
}

// webSteps is what tells the words of a step of the web's while a task is saved: a task made of such a step is born with
// the web's title (tasks.WithWebSteps). Words this very call adds are of who calls.
func (s *Server) webSteps(ctx context.Context, q protocol.TasksSave) (func(string) bool, error) {
	mine := s.notOwners(s.by(ctx))
	if q.ID == "" {
		return func(string) bool { return mine }, nil
	}
	o, err := s.taskOrigins(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.cfg.Tasks.List(ctx)
	if err != nil {
		return nil, err
	}
	t, err := tasks.ResolveTask(all, q.ID, derefString(q.Project))
	if err != nil {
		return nil, nil // Save says what is wrong with the id
	}
	if mine {
		o.touched["tasks/"+t.ID+".md"] = true
	}
	text, err := o.of(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	return func(words string) bool {
		if _, known := text.first[tasks.StepKey(words)]; !known {
			return mine
		}
		return text.web(words)
	}, nil
}

// markSavedSteps puts the web's mark on the steps a save answers with.
func (s *Server) markSavedSteps(ctx context.Context, a *tasks.SaveAnswer) error {
	if len(a.Steps) == 0 {
		return nil
	}
	o, err := s.taskOrigins(ctx)
	if err != nil {
		return err
	}
	text, err := o.of(ctx, a.ID)
	if err != nil {
		return err
	}
	for i := range a.Steps {
		a.Steps[i].Text = tasks.Shown(a.Steps[i].Text, text.web(a.Steps[i].Text))
	}
	return nil
}
