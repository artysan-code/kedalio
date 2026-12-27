package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"kedalio/core/tasks"
	"kedalio/protocol"
)

// The tasks' tools. The task book does the work; these decode the arguments and
// shape nothing: the book's answers are the JSON the tools have always had.

var (
	statuses = []string{"todo", "doing", "waiting", "done", "dropped"}
	groups   = []string{"open", "active", "paused", "closed"}
)

func (s *Server) taskTools() []*tool {
	return []*tool{
		{
			name: protocol.ToolTasksBrief, kind: read, upFront: true,
			scope: flat(levelRead), cloud: true,
			description: "What the user has to do: overdue, today, tomorrow, waiting, agents' work, stalled.",
			schema: object(nil,
				str("project", "it and below"),
				str("day", "YYYY-MM-DD; stalled: now")),
			run: func(ctx context.Context, raw []byte) (any, error) {
				a, err := decode[protocol.TasksBrief](raw)
				if err != nil {
					return nil, err
				}
				if a.Project != "" {
					if a.Project, err = projectPath("project", a.Project); err != nil {
						return nil, err
					}
					if a.Project, _, err = s.fullProject(ctx, a.Project); err != nil {
						return nil, err
					}
				}
				if a.Day != "" && !tasks.ValidDay(a.Day) {
					return nil, refusal("day", "not a day", s.countDays())
				}
				return s.cfg.Tasks.BriefFor(ctx, a.Project, a.Day)
			},
		},
		{
			name: protocol.ToolTasksList, kind: read, upFront: true,
			scope: flat(levelRead), cloud: true, upkeep: true,
			description: "Search tasks, open unless status or group given. Cut at max_chars (says how many are missing); notes, full add more. stalled: stopped moving.",
			schema: object(nil,
				choice("status", append([]string{"open", "all"}, statuses...)),
				choice("group", append([]string{"all"}, groups...)),
				str("project"),
				str("text"),
				str("from", "due from, YYYY-MM-DD"),
				str("to", "due until"),
				str("ref"),
				str("stage"),
				str("label"),
				str("parent"),
				str("for"),
				str("assigned_to"),
				str("worked_by", "as in tasks_save"),
				str("waiting_on"),
				str("about", "page name"),
				str("related"),
				str("blocked_by", "tasks waiting for this id"),
				str("blocks", "tasks this id waits for"),
				boolean("stalled"),
				boolean("notes"),
				boolean("full"),
				integer("limit", 1, 500),
				integer("max_chars", 0, 0, "default 6000; 0 all")),
			run: func(ctx context.Context, raw []byte) (any, error) {
				q, err := decode[protocol.TasksList](raw)
				if err != nil {
					return nil, err
				}
				// «open» and «all» are said of the status and of the group alike: a third of a month's refusals were
				// one word in the other argument
				if q.Group == "all" {
					q.Group = ""
					if q.Status == "" || q.Status == "open" {
						q.Status = "all"
					}
				}
				if q.Status == "open" {
					q.Status = ""
				}
				var fits []string
				if q.Project != "" {
					if q.Project, fits, err = s.fullProject(ctx, q.Project); err != nil {
						return nil, err
					}
				}
				out, err := s.cfg.Tasks.Search(ctx, q)
				if err != nil {
					return nil, err
				}
				if q.Notes || q.Full {
					if err := s.sayFromWebInList(ctx, out); err != nil {
						return nil, err
					}
				}
				if out.Count == 0 && q.Project != "" && len(fits) != 1 {
					return noProject(out, q.Project, fits), nil
				}
				return s.withOpen(ctx, q, out)
			},
		},
		{
			name: protocol.ToolTasksGet, kind: read,
			scope: flat(levelRead), cloud: true, upkeep: true,
			description: "One task in full: fields, notes, last 3 log lines, progress, relations, open parts. Read once per session (tasks_save answers with what changed). Notes cut at max_chars, says how to read on.",
			schema: object([]string{"id"},
				str("id", "id (t-…) or ref"),
				str("project", "for a ref"),
				integer("offset", 0, 0, "notes from character"),
				str("section", "notes section by heading"),
				integer("log", 1, 0, "default 3"),
				integer("max_chars", 0, 0, "notes, default 4000; 0 all")),
			run: func(ctx context.Context, raw []byte) (any, error) {
				q, err := decode[protocol.TasksGet](raw)
				if err != nil {
					return nil, err
				}
				a, err := s.cfg.Tasks.GetOf(ctx, q)
				if err != nil {
					return nil, err
				}
				return a, s.sayFromWeb(ctx, a)
			},
		},
		{
			name: protocol.ToolTasksSave, kind: write,
			scope: flat(levelFull), cloud: true,
			description: "The user says they still have something to do, beside what they ask of you now: add it (title, due), after a look in tasks_list, where it may be already. An appointment, a plan, a list or a message they ask you to write or work out is not one: do it and add nothing. They did it, moved it or changed it: change that task (id): status done, due, log, decision, steps, together in one call. done needs its open steps ticked: steps_check in the same call. An empty value clears a field.",
			schema: object(nil,
				str("id", "id (t-…) or ref"),
				str("title", "max 80 chars"),
				choice("status", statuses),
				nullable(str("project", "path a/b or short name; with a t-… id it moves the task")),
				nullable(str("ref", "project's own name (TASK-495)")),
				nullable(str("parent", "id or ref")),
				nullable(str("notes", "whole body, replacing it; for a part: find/replace, log, steps_*, attach")),
				nullable(str("due", "YYYY-MM-DD")),
				nullable(str("time", "HH:MM")),
				nullable(integer("priority", 1, 3, "1 high, 2 normal, 3 low")),
				nullable(str("stage", "flow step, max 40 chars")),
				nullable(strings_("labels")),
				nullable(strings_("about", "page names, whole list")),
				nullable(strings_("related")),
				nullable(strings_("blocked_by", "ids or refs, whole list")),
				nullable(str("assigned_to", "another person who does it")),
				nullable(str("worked_by", "engine:claude, agent:NAME, run:ID")),
				nullable(str("waiting_on", "name, run:ID, YYYY-MM-DD or task id")),
				nullable(str("for", "another person it is for")),
				nullable(str("repeat", "iCal rule, FREQ=WEEKLY;BYDAY=MO (no COUNT); needs due")),
				nullable(str("snooze", "YYYY-MM-DD: not stalled until then")),
				str("log"),
				str("decision"),
				str("find", "notes: passage occurring once"),
				str("replace", "notes: replacement"),
				strings_("steps_add"),
				ints("steps_check", "indexes"),
				ints("steps_uncheck"),
				ints("steps_promote", "indexes to make tasks"),
				str("attach", "link, project path or [[page]]"),
				str("attach_label")),
			run: func(ctx context.Context, raw []byte) (any, error) {
				q, err := decode[protocol.TasksSave](clearNulls(raw))
				if err != nil {
					return nil, err
				}
				if err := s.checkTask(ctx, q); err != nil {
					return nil, err
				}
				if err := s.taskSecrets(ctx, q); err != nil {
					return nil, err
				}
				if err := s.taskKeep(ctx, q); err != nil {
					return nil, err
				}
				// a client may give back what it was shown: the marks are the server's, never stored
				q.Find, q.Replace = tasks.Unshown(q.Find), tasks.Unshown(q.Replace)
				if q.Notes != nil {
					notes := tasks.Unshown(*q.Notes)
					q.Notes = &notes
				}
				for i := range q.StepsAdd {
					q.StepsAdd[i] = tasks.Unshown(q.StepsAdd[i])
				}
				if err := s.taskConfirm(ctx, &q); err != nil {
					return nil, err
				}
				if q.ID == "" && q.Title == "" {
					return nil, needs("a new task", field{"title", true})
				}
				web, err := s.webSteps(ctx, q)
				if err != nil {
					return nil, err
				}
				a, err := s.cfg.Tasks.Save(tasks.WithWebSteps(ctx, web), q)
				if err != nil {
					return nil, err
				}
				if a == nil {
					return nil, refusal("(arguments)", "nothing to do", "give a title to add a task, or an id with what to change")
				}
				if n := noteOf(ctx); n != nil {
					n.about = "tasks/" + a.ID + ".md"
				}
				if err := s.markSavedSteps(ctx, a); err != nil {
					return nil, err
				}
				out := s.withSimilar(ctx, a) // compares the title as it is
				a.Title = tasks.Shown(a.Title, a.WebWords)
				return out, nil
			},
		},
	}
}

// clearNulls turns a null in the arguments into the empty value of its field: the book clears what it is given empty,
// and the tools have always cleared with null, which a pointer field cannot tell from a field left out.
func clearNulls(raw []byte) []byte {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	empty := map[string]string{"priority": "0", "labels": "[]", "about": "[]", "related": "[]", "blocked_by": "[]"}
	for k, v := range m {
		if !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			continue
		}
		if e, ok := empty[k]; ok {
			m[k] = json.RawMessage(e)
		} else {
			m[k] = json.RawMessage(`""`)
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

// taskConfirm keeps the to-confirm label (tasks.ToConfirm) the server's. A cloud client's new task gets it, and so does
// a task of the owner it updates (any change could put text in front of the owner as his), and its edits cannot take it
// off or put it on another task; a full client's save of a task that has it takes it off.
func (s *Server) taskConfirm(ctx context.Context, q *protocol.TasksSave) error {
	// with no assistant at home a web chat is the owner; a named token never is
	cloud := s.policyOf(ctx) != nil && !(s.cfg.WebOnly && s.webChat(ctx))
	fields := []struct {
		mark  string
		value **string
	}{{tasks.WebStage, &q.Stage}, {tasks.WebFor, &q.For}, {tasks.WebAssigned, &q.AssignedTo}, {tasks.WebWaiting, &q.WaitingOn}}
	marks := []string{tasks.ToConfirm, tasks.WebWords, tasks.WebTouched}
	for _, f := range fields {
		marks = append(marks, f.mark)
	}
	isMark := func(l string) bool {
		return slices.ContainsFunc(marks, func(m string) bool { return strings.EqualFold(strings.TrimSpace(l), m) })
	}
	if cloud && q.Labels != nil {
		if i := slices.IndexFunc(*q.Labels, isMark); i >= 0 {
			return refusal("labels", strings.TrimSpace((*q.Labels)[i])+" is the server's mark on what a cloud client wrote", "leave it out")
		}
	}
	// the task as it is, when the call names one: an id that does not resolve is Save's refusal to give
	var had []string
	var title string
	if q.ID != "" {
		all, err := s.cfg.Tasks.List(ctx)
		if err != nil {
			return err
		}
		if t, err := tasks.ResolveTask(all, q.ID, derefString(q.Project)); err == nil {
			had, title = t.Labels, t.Title
		} else if !cloud {
			return nil
		}
	}
	webs := slices.Contains(had, tasks.WebWords) || slices.Contains(had, tasks.ToConfirm)
	// the title as it was shown, given back, is not the owner writing it
	echo := !cloud && webs && tasks.IsShownTitle(q.Title, title)
	if echo {
		q.Title = title
	}
	written := q.Title != "" && !echo
	// a field given back marked is not set either
	set := false
	for _, f := range fields {
		if p := *f.value; p != nil && !cloud && tasks.Unshown(*p) != *p {
			*f.value = nil
		}
		set = set || *f.value != nil
	}
	var now []string
	// the words of its line: the web's as soon as it chooses one, the owner's again when the title is written at home
	words := cloud && (q.ID == "" || q.Title != "" || q.Ref != nil || q.Project != nil)
	// to-confirm alone is a mark of the releases before this one: the words may be the web's, so they are taken for it
	switch {
	case cloud && (words || webs):
		now = []string{tasks.ToConfirm, tasks.WebWords}
	case cloud:
		now = []string{tasks.WebTouched}
	case webs && !written:
		now = []string{tasks.WebWords}
	}
	for _, f := range fields {
		p, has := *f.value, slices.Contains(had, f.mark)
		switch {
		case cloud && p != nil && *p != "", cloud && p == nil && has, !cloud && !written && !set && has:
			now = append(now, f.mark)
		}
	}
	if len(now) == 0 && !slices.ContainsFunc(had, isMark) {
		return nil
	}
	ls := slices.Clone(had)
	if q.Labels != nil {
		ls = slices.Clone(*q.Labels)
	}
	ls = append(slices.DeleteFunc(ls, isMark), now...)
	q.Labels = &ls
	return nil
}

// taskSecrets refuses a tasks_save whose text holds what the memory never keeps (looksSecret): a task is a page of the
// memory like any other, and its notes, log and decisions are read from every client. The whole notes are judged by
// what they bring, as a page is (newSecretPairs): a task that already holds a pair stays editable.
func (s *Server) taskSecrets(ctx context.Context, q protocol.TasksSave) error {
	fields := map[string]string{"title": q.Title, "log": q.Log, "decision": q.Decision, "replace": q.Replace,
		"attach": q.Attach, "attach_label": q.AttachLabel, "stage": derefString(q.Stage), "waiting_on": derefString(q.WaitingOn),
		"for": derefString(q.For), "assigned_to": derefString(q.AssignedTo), "ref": derefString(q.Ref)}
	for i, st := range q.StepsAdd {
		fields[fmt.Sprintf("steps_add[%d]", i)] = st
	}
	if q.Labels != nil {
		fields["labels"] = strings.Join(*q.Labels, "\n")
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if s.looksSecret(fields[name]) || spokenSecret(fields[name]) {
			return secretIn(name)
		}
	}
	if q.Notes == nil && q.Find == "" {
		return nil
	}
	was := ""
	if q.ID != "" {
		if t, err := s.cfg.Tasks.Find(ctx, q.ID, derefString(q.Project)); err == nil {
			was = t.Notes
		}
	}
	// the notes as they will be: a replace is judged in place, for a pair can be made of the old text and the new
	notes, field := was, "replace"
	if q.Notes != nil {
		notes, field = *q.Notes, "notes"
	}
	if q.Find != "" {
		notes = strings.Replace(notes, q.Find, q.Replace, 1)
	}
	if s.newSecret(was, notes) || len(newSecretPairs(was, notes)) > 0 || newSpokenSecret(was, notes) {
		return secretIn(field)
	}
	return nil
}

func secretIn(field string) error {
	return refusal(field, "it looks like a secret (a password, a token, a credential with its value): never in the memory",
		"say where the secret is kept (the service's panel, the secrets file), never the secret")
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
