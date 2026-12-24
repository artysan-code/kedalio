package mcp

import (
	"context"
	"maps"
	"slices"
	"strings"

	"kedalio/core/memory"
	"kedalio/core/projects"
)

// Ops are the stores the session and project tools read and write besides the memory and the tasks: session_start,
// projects_link, settings_get and settings_set. Without them those tools are not offered.
type Ops struct {
	Projects *projects.Store
}

var memoryListAll = memory.ListOpts{Limit: 100000}

// opsTools are the tools Ops adds; none without Ops.
func (s *Server) opsTools() []*tool {
	if s.cfg.Ops == nil || s.cfg.Ops.Projects == nil {
		return nil
	}
	return []*tool{s.sessionStartTool(), s.projectsLinkTool(), s.settingsGetTool(), s.settingsSetTool()}
}

// knownProjects is every project path: the cards in the projects area and the paths that have a place.
func (s *Server) knownProjects(ctx context.Context) (map[string]bool, error) {
	known := map[string]bool{}
	pages, err := s.cfg.Memory.List(ctx, s.areas.Projects+"/", memoryListAll)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if rest, ok := strings.CutPrefix(p.Path, s.areas.Projects+"/"); ok {
			if path, ok := strings.CutSuffix(rest, "/card.md"); ok && path != "" {
				known[path] = true
			}
		}
	}
	if s.cfg.Ops == nil || s.cfg.Ops.Projects == nil {
		return known, nil
	}
	placed, err := s.cfg.Ops.Projects.Known(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range placed {
		known[p] = true
	}
	return known, nil
}

// fullProject is the project a short name means: `fieldnotes` is `work/fieldnotes` when no project is called just that and
// only one ends so. A session saved its tasks under the long name, the next asked with the folder's and was told «no
// tasks». A name that is a project's, or that fits none or more than one, stays as it is; fits is what it could mean.
func (s *Server) fullProject(ctx context.Context, name string) (project string, fits []string, err error) {
	want := projects.CleanPath(name)
	if want == "" {
		return name, nil, nil
	}
	known, err := s.knownProjects(ctx)
	if err != nil {
		return "", nil, err
	}
	used, err := s.cfg.Tasks.ProjectNames(ctx)
	if err != nil {
		return "", nil, err
	}
	for _, p := range used {
		if p = projects.CleanPath(p); p != "" {
			known[p] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(known)) {
		if p == want || strings.HasPrefix(p, want+"/") {
			return want, []string{want}, nil
		}
		if strings.HasSuffix(p, "/"+want) {
			fits = append(fits, p)
		}
	}
	if len(fits) == 1 {
		return fits[0], fits, nil
	}
	return want, fits, nil
}
