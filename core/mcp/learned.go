package mcp

import (
	"context"
	"strings"
)

// maxSkillsShown is how many skills a session start lists for a project: title and one line each.
const maxSkillsShown = 8

// learnedForSession adds what the memory has learned about the owner to a session start: their rules on what not to
// keep (`keep`), their short profile (`profile`) and the skills linked to the project (`skills`). What is not there is
// left out, so a memory that has none of it answers as before.
func (s *Server) learnedForSession(ctx context.Context, project string, out map[string]any) error {
	if k, err := s.keepForSession(ctx); err != nil {
		return err
	} else if k != nil {
		out["keep"] = k
	}
	if p, err := s.profileForSession(ctx); err != nil {
		return err
	} else if p != nil {
		out["profile"] = p
	}
	all, err := s.cfg.Memory.List(ctx, s.areas.Skills+"/", memoryListAll)
	if err != nil || len(all) == 0 {
		return err
	}
	skills := map[string]any{"count": len(all)}
	if project != "" {
		linked, err := s.skillsLinkedTo(ctx, project)
		if err != nil {
			return err
		}
		if len(linked) > 0 {
			skills["linked"] = linked
		}
	}
	out["skills"] = skills
	return nil
}

// skillsLinkedTo are the skills the project's card links to or that link to it, at most maxSkillsShown, each as its
// path, title and the sentence under the title.
func (s *Server) skillsLinkedTo(ctx context.Context, project string) ([]map[string]string, error) {
	card, err := s.cardPath(ctx, project)
	if err != nil {
		return nil, err
	}
	links, err := s.cfg.Memory.Links(ctx, card, nil)
	if err != nil {
		return nil, err
	}
	var paths []string
	seen := map[string]bool{}
	add := func(p string) {
		if strings.HasPrefix(p, s.areas.Skills+"/") && !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for _, l := range links.Out {
		add(l.Path)
	}
	for _, b := range links.Back {
		add(b)
	}
	var out []map[string]string
	for _, p := range paths {
		if len(out) == maxSkillsShown {
			break
		}
		d, err := s.cfg.Memory.Get(ctx, p)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		out = append(out, map[string]string{"path": d.Path, "title": d.Title, "line": ledeOf(d.Body)})
	}
	return out, nil
}

// ledeOf is the first plain line under a page's title, cut to a short line.
func ledeOf(body string) string {
	lines := strings.Split(strings.TrimSpace(withoutFront(body)), "\n")
	for _, l := range lines[1:] {
		if l = strings.TrimSpace(l); l != "" && !notPlain.MatchString(l) {
			if r := []rune(l); len(r) > 160 {
				return string(r[:160]) + "…"
			}
			return l
		}
	}
	return ""
}
