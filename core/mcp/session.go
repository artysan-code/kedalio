package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kedalio/core/memory"
	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// session_start: what a session learns when it starts, in one call, assembled from the
// memory, the tasks, the places and the settings. It only reads, and only what exists. It is read at every session
// start, so every list is short and every task one line.

// listMax is how many lines a list of tasks shows before it says how many more there are.
const listMax = 6

// taskLine is a task as one line: its id, its ref, its title, and the day and time when they say something.
// A session reads these lines by itself, before anyone asks, and an assistant takes a likely order in a title for the
// owner's: words a cloud client chose are not among them, only that the task is there and where to read it.
func taskLine(t tasks.Task, withDay bool) string {
	var when []string
	if withDay && t.Due != "" {
		when = append(when, t.Due)
	}
	if t.Time != "" {
		when = append(when, t.Time)
	}
	line := t.ID
	if tasks.HasWebWords(t) {
		line += " (its words came from the web: tasks_get shows them)"
	} else {
		if t.Ref != "" {
			line += " " + t.Ref
		}
		line += " " + t.Title
	}
	if slices.Contains(t.Labels, tasks.WebTouched) {
		line += " (changed from the web)"
	}
	if len(when) > 0 {
		line += " · " + strings.Join(when, " ")
	}
	return line
}

// capped is at most listMax lines, the last saying how many were left out.
func capped(lines []string) []string {
	if len(lines) <= listMax {
		return lines
	}
	return append(append([]string{}, lines[:listMax-1]...), fmt.Sprintf("+%d more", len(lines)-listMax+1))
}

func (s *Server) sessionStartTool() *tool {
	return &tool{
		name: protocol.ToolSessionStart, kind: read, upFront: true, scope: flat(levelRead), cloud: true, upkeep: true,
		description: "Call first in every conversation. Answers the project (or the folder question: ask the owner, then projects_link), card, prefs, tasks due and in progress, urgent ones, unread inbox.",
		schema: object(nil,
			str("dir", "session folder"),
			str("remote", "its git remote"),
			str("project", "the project, when known")),
		run: func(ctx context.Context, raw []byte) (any, error) {
			a, err := decode[protocol.SessionStart](raw)
			if err != nil {
				return nil, err
			}
			return s.sessionStart(ctx, a)
		},
	}
}

func (s *Server) sessionStart(ctx context.Context, a protocol.SessionStart) (map[string]any, error) {
	ps := s.cfg.Ops.Projects
	linked, err := ps.Resolve(ctx, a.Dir, a.Remote)
	if err != nil {
		return nil, err
	}
	project := linked
	if a.Project != "" {
		if project, _, err = s.fullProject(ctx, a.Project); err != nil {
			return nil, err
		}
	}

	if n := noteOf(ctx); n != nil {
		n.about = project
	}

	folder, err := s.folderState(ctx, a, linked)
	if err != nil {
		return nil, err
	}

	all, err := s.cfg.Tasks.List(ctx)
	if err != nil {
		return nil, err
	}
	waiting := len(all)
	all = tasks.Confirmed(all)
	waiting -= len(all)
	b := tasks.Brief(all, time.Now(), s.cfg.Tasks.Me, s.zone)
	here := func(t tasks.Task) bool {
		p := projects.CleanPath(t.Project)
		return project != "" && (p == project || strings.HasPrefix(p, project+"/"))
	}
	var overdue, today, urgent []string
	for _, t := range b.Overdue {
		if here(t) {
			overdue = append(overdue, taskLine(t, true))
		}
	}
	for _, t := range append(append([]tasks.Task{}, b.Missed...), b.Today...) {
		if here(t) {
			today = append(today, taskLine(t, false))
		}
	}
	// «there is an urgent task on project B today»: high priority, due today or late, elsewhere
	for _, t := range append(append(append([]tasks.Task{}, b.Overdue...), b.Missed...), b.Today...) {
		if !here(t) && t.Priority == 1 {
			line := taskLine(t, true)
			if t.Project != "" && !tasks.HasWebWords(t) {
				line = projects.CleanPath(t.Project) + ": " + line
			}
			urgent = append(urgent, line)
		}
	}

	var card any
	var stale any
	var due map[string]int
	if project != "" {
		cardPath, err := s.cardPath(ctx, project)
		if err != nil {
			return nil, err
		}
		if due, err = s.dueIn(ctx, path.Dir(cardPath)+"/"); err != nil {
			return nil, err
		}
		d, err := s.cfg.Memory.Get(ctx, cardPath)
		if err != nil {
			return nil, err
		}
		if d != nil {
			full := strings.TrimSpace(withoutFront(d.Body))
			text, err := s.withoutOthers(ctx, d.Path, full)
			if err != nil {
				return nil, err
			}
			c := map[string]any{"text": text, "rev": d.Rev, "updated": d.Updated}
			if text != full {
				c["left_out"] = "lines the owner did not write: memory_read shows them"
			}
			card = c
			if v := memory.FrontMatter(d.Body)["memory_stale"]; v != "" {
				stale = v
			}
		}
	}

	var prefs json.RawMessage
	if project != "" {
		set, err := ps.SettingOf(ctx, project, "session")
		if err != nil {
			return nil, err
		}
		if v := string(set.Value); v != "null" && v != "{}" {
			prefs = set.Value
		}
	}
	inbox, err := s.inboxCount(ctx)
	if err != nil {
		return nil, err
	}
	entries, _, err := s.inboxEntries(ctx)
	if err != nil {
		return nil, err
	}
	// the entries a cloud client left are counted apart: the upkeep leaves them, so only the owner takes them out
	box := map[string]any{"count": inbox}
	fromCloud := 0
	for _, e := range entries {
		if e.cloud {
			fromCloud++
		}
	}
	if fromCloud > 0 {
		box["from_cloud"] = fromCloud
	}
	var proj any
	if project != "" {
		proj = project
	}
	up, err := s.upkeepState(ctx)
	if err != nil {
		return nil, err
	}
	clock := s.cfg.Tasks.Clock()
	out := map[string]any{
		"today": clock.Today, "weekday": clock.Weekday,
		"project": proj, "folder": folder, "card": card,
		"own":    map[string]any{"overdue": capped(nonNil(overdue)), "today": capped(nonNil(today))},
		"urgent": capped(nonNil(urgent)),
		"inbox":  box, "upkeep": up,
	}
	// what is empty is left out (missed is always empty here: the brief has the missed ones); a client reads an absent
	// prefs or memory_stale as empty
	if waiting > 0 {
		out["to_confirm"] = waiting
	}
	changed, err := s.upkeepChanged(ctx)
	if err != nil {
		return nil, err
	}
	if changed != nil {
		out["upkeep_changed"] = changed
	}
	if len(prefs) > 0 {
		out["prefs"] = prefs
	}
	if stale != nil {
		out["memory_stale"] = stale
	}
	if len(due) > 0 {
		out["due_pages"] = due
	}
	if err := s.learnedForSession(ctx, project, out); err != nil {
		return nil, err
	}
	// what is still to do here and not said above, the work in progress first: an assistant told «that one is done» finds
	// which one, and one asked what is left does not say «nothing». With no project, the tasks that have none.
	said := strings.Join(slices.Concat(overdue, today, urgent), "\n")
	var open []string
	for _, inHand := range []bool{true, false} {
		for _, t := range all {
			ours := here(t) || project == "" && t.Project == ""
			if t.Status.Closed() || (t.Status == tasks.Doing) != inHand || !ours || strings.Contains(said, t.ID) {
				continue
			}
			line := taskLine(t, true)
			if inHand {
				line += " · in progress"
				if p := tasks.ProgressOf(t.Notes, tasks.ClosedIn(all)); p != nil {
					line += fmt.Sprintf(" %d/%d", p.Done, p.Total)
				}
			}
			open = append(open, line)
		}
	}
	if len(open) > 0 {
		out["open"] = capped(open)
	}
	// only while the owner has turned `people` on is the page read: while off the answer is as it was, page or not
	if s.enabled(ctx).Has("people") {
		p, err := s.peopleForSession(ctx)
		if err != nil {
			return nil, err
		}
		out["people"] = p
	}
	// only while the owner has turned `updates` on: while off nothing is read and no request can start
	if s.cfg.Updates != nil && s.enabled(ctx).Has("updates") {
		if line := s.cfg.Updates.Check(ctx); line != "" {
			out["update"] = line
		}
	}
	return out, nil
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// folderState is `known` (the folder is a place of a project), `ignored` (the owner answered «no project» for it), `none`
// (no folder was given, or nothing in it suggests a project), or the question to ask, answered with projects_link.
func (s *Server) folderState(ctx context.Context, a protocol.SessionStart, linked string) (any, error) {
	ps := s.cfg.Ops.Projects
	if linked != "" {
		return "known", nil
	}
	if a.Dir == "" {
		return "none", nil
	}
	if ig, err := ps.Ignored(ctx, a.Dir); err != nil || ig {
		if err != nil {
			return nil, err
		}
		return "ignored", nil
	}
	known, err := s.knownProjects(ctx)
	if err != nil {
		return nil, err
	}
	byRepo := map[string]string{}
	places, err := ps.Places(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		if p.Kind == "repo" {
			byRepo[projects.SameRemote(p.Value)] = p.Path
		}
	}
	prop := projects.Propose(a.Dir, a.Remote, known, byRepo)
	if prop == nil {
		return "none", nil
	}
	parts := strings.Split(strings.Trim(projects.SameDir(a.Dir), "/"), "/")
	base := parts[len(parts)-1]
	group := strings.Split(prop.Path, "/")
	fresh := projects.PathOf(append(append([]string{}, group[:len(group)-1]...), base)...)
	var freshVal any
	if fresh != "" && fresh != prop.Path && !known[fresh] {
		freshVal = fresh
	}
	return map[string]any{"ask": map[string]any{
		"proposal": prop, "nearby": nonNil(projects.Nearby(prop.Path, slices.Sorted(maps.Keys(known)), 3)), "fresh": freshVal,
	}}, nil
}

// inboxCount is the entries waiting in the inbox page: each is a line starting «- ».
func (s *Server) inboxCount(ctx context.Context) (int, error) {
	d, err := s.cfg.Memory.Get(ctx, s.areas.Inbox+"/inbox.md")
	if err != nil || d == nil {
		return 0, err
	}
	n := 0
	for _, l := range strings.Split(d.Body, "\n") {
		if strings.HasPrefix(l, "- ") {
			n++
		}
	}
	return n, nil
}

// dueIn counts, in the project's own folder only (one indexed range, not the whole memory), the pages whose `until` passed
// in the last memory.ExpiredRecentDays days and those to check again. Nil when both are zero, so the answer carries nothing.
func (s *Server) dueIn(ctx context.Context, folder string) (map[string]int, error) {
	today := s.today()
	d, err := s.cfg.Memory.Due(ctx, folder, today)
	if err != nil {
		return nil, err
	}
	t, _ := time.Parse("2006-01-02", today)
	since := t.AddDate(0, 0, -memory.ExpiredRecentDays).Format("2006-01-02")
	expired := 0
	for _, e := range d.Expired {
		if e.Until >= since {
			expired++
		}
	}
	if expired == 0 && len(d.ToCheck) == 0 {
		return nil, nil
	}
	return map[string]int{"expired": expired, "to_check": len(d.ToCheck)}, nil
}
