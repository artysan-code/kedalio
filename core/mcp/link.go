package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// projects_link: the answer to the folder question session_start asks with
// `folder: {ask}`. The session asks the owner in the conversation and calls this to link the folder to a project, make a
// new one, or mark the folder «not a project». The same tool fixes a wrong link: move a place to another project, detach
// it, or rename a whole project.

var branchRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)

func (s *Server) projectsLinkTool() *tool {
	return &tool{
		name: protocol.ToolProjectsLink, kind: write,
		scope: by("op", map[string]level{"list": levelRead, "link": levelFull, "create": levelFull, "ignore": levelFull,
			"move": levelFull, "detach": levelFull, "rename": levelFull},
			func(a protocol.ProjectsLink) string { return a.Op }),
		description: "Answer session_start's folder question once the owner chose, or fix a wrong link. Returns {project, path, needs?}; needs [environments]: agree them with the owner, then settings_set project.PATH.environments. list: all projects.",
		schema: object([]string{"op"},
			choice("op", []string{"link", "create", "ignore", "move", "detach", "rename", "list"},
				"link: into a project; create: a new one; ignore: not a project; move: a place to another project; detach: remove a place; rename: the project with its places, settings, tasks, pages"),
			str("dir", "absolute path; link, create, ignore; move, detach: the folder place"),
			str("project", "link, move: the project; rename: the one to rename; list: only it and below"),
			str("name", "create: lower case a/b/c; rename: the new path"),
			str("repo", "git remote; link, create: becomes the repository; move, detach: the repository place"),
			str("branch", "default branch")),
		run: func(ctx context.Context, raw []byte) (any, error) {
			a, err := decode[protocol.ProjectsLink](raw)
			if err != nil {
				return nil, err
			}
			return s.linkFolder(ctx, a)
		},
	}
}

// placeRefusal turns a refusal of the projects store into one the tool answers, any other error stays the core's own.
// The hint is the caller's: the fix is not the same for a move, a detach and a rename.
func placeRefusal(field string, err error, hint string) error {
	var r *projects.RefusedError
	if errors.As(err, &r) {
		return refusal(field, r.Msg, hint)
	}
	return err
}

// projectPath cleans and checks a project path the caller gave.
func projectPath(field, given string) (string, error) {
	path := projects.CleanPath(given)
	if !projects.Name.MatchString(path) || len(path) > 120 {
		return "", refusal(field, "project is a path: lower case, a/b/c", "choose the project again")
	}
	return path, nil
}

func (s *Server) linkFolder(ctx context.Context, a protocol.ProjectsLink) (any, error) {
	ps := s.cfg.Ops.Projects
	switch a.Op {
	case "list":
		return s.listProjects(ctx, a)
	case "rename":
		return s.renameProject(ctx, a)
	case "move":
		return s.movePlaces(ctx, a)
	case "detach":
		if err := needs("op detach", field{"dir or repo", a.Dir == "" && a.Repo == ""}); err != nil {
			return nil, err
		}
		gone, err := ps.Detach(ctx, a.Dir, a.Repo)
		if err != nil {
			return nil, placeRefusal("dir", err, "it is no place: nothing to detach, check with session_start")
		}
		out := []map[string]string{}
		for _, p := range gone {
			out = append(out, map[string]string{"kind": p.Kind, "value": p.Value, "project": p.Path})
		}
		return map[string]any{"detached": out}, nil
	}
	if a.Dir == "" {
		return nil, refusal("dir", "empty", "give the folder's absolute path")
	}
	if a.Op == "ignore" {
		// «not a project» for a folder that is a place would leave both true, and the place wins in session_start
		if holder, err := ps.PlaceOf(ctx, a.Dir); err != nil {
			return nil, err
		} else if holder != "" {
			return nil, refusal("dir", "the folder is a place of "+holder, "remove it first with op=detach")
		}
		if err := ps.Ignore(ctx, a.Dir); err != nil {
			return nil, err
		}
		return map[string]any{"project": nil, "path": nil, "ignored": true}, nil
	}
	given, name := a.Project, "project"
	if a.Op == "create" {
		given, name = a.Name, "name"
	}
	if given == "" {
		return nil, refusal(name, "missing", a.Op+" needs the project's path")
	}
	path, err := projectPath(name, given)
	if err != nil {
		return nil, err
	}
	known, err := s.knownProjects(ctx)
	if err != nil {
		return nil, err
	}
	// a nested folder may be a project of its own; only a folder that already is another project's place is not moved
	// by a tool call. The same project is a no-op that still answers.
	claimed, err := ps.PlaceOf(ctx, a.Dir)
	if err != nil {
		return nil, err
	}
	if claimed != "" && claimed != path {
		return nil, refusal("dir", "the folder is a place of "+claimed+" already", "link it to "+claimed+", move it with op=move, or remove that place with op=detach")
	}
	created := false
	switch a.Op {
	case "create":
		created = !known[path]
		// a bare name under work/ or personal/ files the project outside the owner's tree
		if !strings.Contains(path, "/") {
			if p := projects.Propose(a.Dir, "", known, nil); p != nil && p.Why == "path" {
				return nil, refusal(name, "a project in a work/ or personal/ folder is filed under it", "use name="+p.Path)
			}
		}
	default:
		if !known[path] {
			return nil, refusal(name, "no project "+path+": answer create to make it", "choose the project again")
		}
	}
	if err := ps.AddPlace(ctx, path, "folder", projects.SameDir(a.Dir), ""); err != nil {
		return nil, err
	}
	if err := ps.Unignore(ctx, a.Dir); err != nil {
		return nil, err
	}
	repo := "none"
	if addr := projects.RepoAddress(a.Repo); addr != "" {
		holder, err := ps.RepoHolder(ctx, addr)
		if err != nil {
			return nil, err
		}
		if holder != "" {
			repo = "already"
		} else {
			branch := ""
			if branchRe.MatchString(a.Branch) {
				branch = a.Branch
			}
			if err := ps.AddPlace(ctx, path, "repo", addr, branch); err != nil {
				return nil, err
			}
			repo = "added"
		}
	}
	out := map[string]any{"project": path, "path": path, "created": created, "repo": repo}
	envs, err := ps.SettingOf(ctx, path, "environments")
	if err != nil {
		return nil, err
	}
	var list []any
	if json.Unmarshal(envs.Value, &list) != nil || len(list) == 0 {
		out["needs"] = []string{"environments"}
	}
	return out, nil
}

// listProjects answers every known project with its folders, repository and open tasks, or only the one a.Project names
// and what is below it. It is how a client learns the paths that move, detach and rename take.
func (s *Server) listProjects(ctx context.Context, a protocol.ProjectsLink) (any, error) {
	only := ""
	if a.Project != "" {
		var err error
		if only, err = projectPath("project", a.Project); err != nil {
			return nil, err
		}
	}
	known, err := s.knownProjects(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.cfg.Ops.Projects.Places(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.cfg.Tasks.List(ctx)
	if err != nil {
		return nil, err
	}
	open := map[string]int{}
	for _, t := range all {
		if t.Status != tasks.Done && t.Status != tasks.Dropped {
			open[t.Project]++
			// work on a project with no card and no place is still a project the owner has
			if t.Project != "" {
				known[t.Project] = true
			}
		}
	}
	var paths []string
	for p := range known {
		if only == "" || tasks.InProject(only, p) {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	out := []map[string]any{}
	for _, p := range paths {
		e := map[string]any{"path": p, "folders": []string{}}
		for _, pl := range places {
			switch {
			case pl.Path != p:
			case pl.Kind == projects.KindFolder:
				e["folders"] = append(e["folders"].([]string), pl.Value)
			case pl.Kind == projects.KindRepo:
				e["repo"] = pl.Value
				if pl.Branch != "" {
					e["branch"] = pl.Branch
				}
			}
		}
		if n := open[p]; n > 0 {
			e["open_tasks"] = n
		}
		out = append(out, e)
	}
	return map[string]any{"projects": out}, nil
}

// movePlaces gives a folder place and/or a repository place to another, known project.
func (s *Server) movePlaces(ctx context.Context, a protocol.ProjectsLink) (any, error) {
	if err := needs("op move", f("project", a.Project), field{"dir or repo", a.Dir == "" && a.Repo == ""}); err != nil {
		return nil, err
	}
	to, err := projectPath("project", a.Project)
	if err != nil {
		return nil, err
	}
	known, err := s.knownProjects(ctx)
	if err != nil {
		return nil, err
	}
	if !known[to] {
		return nil, refusal("project", "no project "+to, "link or create it first, or use op=rename")
	}
	from, moved, err := s.cfg.Ops.Projects.MovePlaces(ctx, a.Dir, a.Repo, to)
	if err != nil {
		return nil, placeRefusal("dir", err, "check the project's places with session_start, or use op=link")
	}
	list := []map[string]string{}
	for _, p := range moved {
		list = append(list, map[string]string{"kind": p.Kind, "value": p.Value})
	}
	return map[string]any{"project": to, "from": from, "moved": list}, nil
}

// projectPages are the pages under a project's folder that belong to it: not those in a sub-project's folder (a folder
// below it that has its own card) nor the sub-project's own page beside that folder, which stay with the sub-project.
func (s *Server) projectPages(ctx context.Context, path string) ([]string, error) {
	prefix := s.areas.Projects + "/" + path + "/"
	infos, err := s.cfg.Memory.List(ctx, prefix, memoryListAll)
	if err != nil {
		return nil, err
	}
	subs := map[string]bool{}
	for _, p := range infos {
		if dir, ok := strings.CutSuffix(strings.TrimPrefix(p.Path, prefix), "/card.md"); ok && dir != "" {
			subs[dir] = true
		}
	}
	var out []string
	for _, p := range infos {
		rel := strings.TrimPrefix(p.Path, prefix)
		own := !subs[strings.TrimSuffix(rel, ".md")]
		for i, c := range rel {
			if c == '/' && subs[rel[:i]] {
				own = false
				break
			}
		}
		if own {
			out = append(out, p.Path)
		}
	}
	return out, nil
}

// renameProject renames a whole project: its places and settings in one transaction, then its tasks and its pages one
// by one. Nothing is changed before the two paths are checked; what fails afterwards is named, and a second call moves it.
func (s *Server) renameProject(ctx context.Context, a protocol.ProjectsLink) (any, error) {
	if err := needs("op rename", f("project", a.Project), f("name", a.Name)); err != nil {
		return nil, err
	}
	from, err := projectPath("project", a.Project)
	if err != nil {
		return nil, err
	}
	to, err := projectPath("name", a.Name)
	if err != nil {
		return nil, err
	}
	ps := s.cfg.Ops.Projects
	// pages of `to` would count as pages of `from` and land under to/b/...; the other way round is a merge of a child
	// into its ancestor, whose pages are the ancestor's own (a sub-project with a card keeps its path)
	if strings.HasPrefix(to, from+"/") {
		return nil, refusal("name", to+" is inside "+from, "rename to a path that is not inside the project; to merge a child into its parent, rename the child to the parent")
	}
	if _, _, err := ps.CheckRename(ctx, from, to); err != nil {
		return nil, placeRefusal("name", err, "do what the reason names, then call rename again")
	}
	pages, err := s.projectPages(ctx, from)
	if err != nil {
		return nil, err
	}
	fromPrefix, toPrefix := s.areas.Projects+"/"+from+"/", s.areas.Projects+"/"+to+"/"
	ownFrom, ownTo := s.areas.Projects+"/"+from+".md", s.areas.Projects+"/"+to+".md"
	destOf := func(p string) string {
		if p == ownFrom {
			return ownTo
		}
		return toPrefix + strings.TrimPrefix(p, fromPrefix)
	}
	// the project's own page goes along; in a merge into an ancestor it is in the ancestor's folder already, and stays
	if !strings.HasPrefix(from, to+"/") {
		if d, err := s.cfg.Memory.Get(ctx, ownFrom); err != nil {
			return nil, err
		} else if d != nil {
			pages = append(pages, ownFrom)
		}
	}
	var clash []string
	for _, p := range pages {
		dest := destOf(p)
		if ex, err := s.cfg.Memory.Get(ctx, dest); err != nil {
			return nil, err
		} else if ex != nil {
			clash = append(clash, dest)
		}
	}
	if len(clash) > 0 {
		fix := "merge or move them away first"
		if slices.Contains(clash, toPrefix+"card.md") {
			fix = "the two cards meet: append what to keep of " + from + "'s card to " + to + "'s (memory_write append), delete the old one (memory_delete) or move it under another name, then call rename again; other pages: merge or move them away first"
		}
		return nil, refusal("name", "these pages exist already: "+strings.Join(clash, ", "), fix)
	}
	var mine []tasks.Task
	all, err := s.cfg.Tasks.Query(ctx, tasks.Filter{Project: from})
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		// the filter takes the sub-projects too; those keep their path
		if t.Project == from {
			mine = append(mine, t)
		}
	}
	// one ref names one task in a project: checked here, since the moves below go past tasks_save
	every, err := s.cfg.Tasks.List(ctx)
	if err != nil {
		return nil, err
	}
	var twice []string
	for _, t := range mine {
		if t.Ref == "" || t.Status == tasks.Dropped {
			continue
		}
		if other := tasks.RefTaken(every, t.Ref, to, t.ID); other != nil {
			twice = append(twice, t.Ref+" ("+t.ID+" and "+other.ID+")")
		}
	}
	if len(twice) > 0 {
		return nil, refusal("name", "a task of each project has the same ref: "+strings.Join(twice, ", "), "give one of the two another ref with tasks_save, then call rename again")
	}
	places, settings, err := ps.Rename(ctx, from, to)
	if err != nil {
		return nil, placeRefusal("name", err, "do what the reason names, then call rename again")
	}
	if places+settings+len(mine)+len(pages) == 0 {
		return nil, refusal("project", "no project "+from, "check the path with session_start")
	}
	var notMoved, logNotWritten []string
	movedTasks, movedPages := 0, 0
	for _, t := range mine {
		// the move and the log line are two steps so that a failed log is told apart from a task not moved
		if _, err := s.cfg.Tasks.UpdateWith(ctx, t.ID, func(tasks.Task) (tasks.Input, error) {
			return tasks.Input{Project: tasks.S(to)}, nil
		}, ""); err != nil {
			notMoved = append(notMoved, "task "+t.ID+" ("+err.Error()+")")
			continue
		}
		// the task is moved from here on: a failed log line is reported apart, a rerun would not find the task at `from`
		movedTasks++
		if _, err := s.cfg.Tasks.Save(ctx, protocol.TasksSave{ID: t.ID, Log: "project renamed from " + from}); err != nil {
			logNotWritten = append(logNotWritten, t.ID)
		}
	}
	for _, p := range pages {
		res, err := s.movePage(ctx, protocol.MemoryWrite{From: p, To: destOf(p)})
		if r, ok := res.(refused); ok && err == nil {
			err = errors.New(strings.Join(r.Errors, "; "))
		}
		if err != nil {
			notMoved = append(notMoved, "page "+p+" ("+err.Error()+")")
			continue
		}
		movedPages++
	}
	out := map[string]any{"project": to, "from": from, "places": places, "settings": settings, "tasks": movedTasks, "pages": movedPages}
	if len(logNotWritten) > 0 {
		out["log_not_written"] = logNotWritten
	}
	if len(notMoved) > 0 {
		out["not_moved"] = notMoved
		out["hint"] = "call rename again"
	}
	return out, nil
}
