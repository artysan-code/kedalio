package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"kedalio/core/mirror"
	"kedalio/core/projects"
	"kedalio/core/tasks"
)

// ImportState is what a page of an export meets in the memory it is imported into.
type ImportState int

const (
	// ImportNew: no live page of that path; it can be written.
	ImportNew ImportState = iota
	// ImportSame: a live page with exactly this text is there already.
	ImportSame
	// ImportDiffers: a live page of that path with another text is there; an import never replaces a page.
	ImportDiffers
)

// bookOwned is a page the tasks tools write, not memory_write: a task, and a saved view. They carry the task book's own
// front matter, so the rules about a note's title and lede do not apply; they are judged by the task book's reading.
func bookOwned(path string) bool {
	return (isTaskPath(path) && !tasks.IsLogPath(path)) || strings.HasPrefix(path, "views/")
}

// secretReasons is what the memory's write says about a text that holds a secret or a credential.
func (s *Server) secretReasons(body string) []string {
	var reasons []string
	if s.newSecret("", body) {
		reasons = append(reasons, "it contains what looks like a secret: never in the memory")
	}
	if names := newSecretPairs("", body); len(names) > 0 {
		reasons = append(reasons, "it contains what looks like a credential ("+strings.Join(names, ", ")+" with a value)")
	}
	return reasons
}

// ImportJudge judges a page of an export as memory_write op write would, as if no page of that path were there, and
// writes nothing. The pages the tasks tools own (a task, a saved view) are judged by the task book's own reading of
// them, not by the note rules, and a task or view that does not read is refused, as it would not work once written.
func (s *Server) ImportJudge(ctx context.Context, path, body string) ([]string, error) {
	if bookOwned(path) {
		var reasons []string
		switch {
		case strings.HasPrefix(path, "views/"):
			reasons = tasks.CheckViewPage(path, body)
		default:
			reasons = tasks.CheckTaskPage(path, body)
		}
		if s.pathSecret(path) {
			reasons = append(reasons, pathSecretReason)
		}
		return append(reasons, s.secretReasons(body)...), nil
	}
	v, err := s.check(ctx, path, body, "", true, true)
	return v.errors, err
}

// ImportCheck judges a page of an export as memory_write op write would judge it, without writing it: the path's own
// rules (diary names, title, lede, length), and no secret, so the reasons come in the same words. A path is taken as
// the export has it, which is how the memory keyed it. A similar-title page is no reason here: the pages of an export
// lived together already. A page that is there is not judged, only told as ImportSame or ImportDiffers.
func (s *Server) ImportCheck(ctx context.Context, path, body string) (ImportState, []string, error) {
	cur, err := s.cfg.Memory.Get(ctx, path)
	if err != nil {
		return ImportNew, nil, err
	}
	if cur != nil {
		if cur.Body == body {
			return ImportSame, nil, nil
		}
		return ImportDiffers, nil, nil
	}
	reasons, err := s.ImportJudge(ctx, path, body)
	return ImportNew, reasons, err
}

// ImportCheckProjects judges the entries of an export's projects.json with the rules of the tools that write them: a
// project path as projects_link has it, a repository place as an https address and a branch name, a folder place as
// SameDir, only the settings settings_set knows, each with the value it accepts, and no secret in any text. It
// replaces the entries it normalises with what those tools store, and returns the reasons the file is refused.
func (s *Server) ImportCheckProjects(pj *mirror.Projects) []string {
	var reasons []string
	no := func(format string, a ...any) { reasons = append(reasons, fmt.Sprintf(format, a...)) }
	secret := func(what, text string) {
		for _, r := range s.secretReasons(text) {
			no("%s: %s", what, r)
		}
	}
	for i := range pj.Projects {
		pr := &pj.Projects[i]
		// before any message that names the project: a refusal never echoes what it refuses
		if s.pathSecret(pr.Path) {
			no("project %d: %s", i+1, pathSecretShort)
			continue
		}
		if !projects.Name.MatchString(pr.Path) {
			no("project %q: not a project path (lower case segments of a-z, 0-9, dot, dash, underscore)", pr.Path)
			continue
		}
		for j := range pr.Places {
			pl := &pr.Places[j]
			what := fmt.Sprintf("place %s of %s", pl.Kind, pr.Path)
			secret(what, pl.Value+"\n"+pl.Branch)
			switch pl.Kind {
			case projects.KindFolder:
				if pl.Value = projects.SameDir(pl.Value); pl.Value == "" || pl.Branch != "" {
					no("%s: a folder place has a folder and no branch", what)
				}
			case projects.KindRepo:
				addr := projects.RepoAddress(pl.Value)
				if addr == "" || !strings.HasPrefix(strings.TrimSpace(pl.Value), "https://") {
					no("%s: not an https repository address", what)
				}
				pl.Value = addr
				if pl.Branch != "" && !branchRe.MatchString(pl.Branch) {
					no("%s: not a branch name", what)
				}
			default:
				no("%s: a place is a folder or a repo", what)
			}
		}
		for name, raw := range pr.Settings {
			what := fmt.Sprintf("setting %s of %s", name, pr.Path)
			secret(what, string(raw))
			var clean json.RawMessage
			var err error
			switch name {
			case "session":
				clean, err = cleanSessionPrefs(raw)
			case "environments":
				clean, err = cleanEnvironments(raw)
			default:
				no("%s: no such setting (session and environments are the ones a project has)", what)
				continue
			}
			if err != nil {
				no("%s: %s", what, err)
				continue
			}
			pr.Settings[name] = clean
		}
	}
	for i, dir := range pj.Ignored {
		what := fmt.Sprintf("ignored folder %d", i+1)
		if projects.SameDir(dir) == "" {
			no("%s: empty", what)
		}
		if s.pathSecret(dir) {
			no("%s: %s", what, pathSecretShort)
		}
		secret(what, dir)
	}
	return reasons
}

// ImportPage writes a page of an export if ImportCheck finds it new and without reasons against it. It returns the
// state and the reasons; the page is written only when the state is ImportNew and there are none.
func (s *Server) ImportPage(ctx context.Context, path, body string) (ImportState, []string, error) {
	st, reasons, err := s.ImportCheck(ctx, path, body)
	if err != nil || st != ImportNew || len(reasons) > 0 {
		return st, reasons, err
	}
	if _, err := s.cfg.Memory.Write(ctx, path, body, s.cfg.By); err != nil {
		return st, nil, err
	}
	return st, nil, nil
}

// ImportWarnings are what a page of an export holds that memory_write would refuse as new but an import does not: a
// `checked` or `until` that is not a real day. They are warnings, not reasons: an export made before those keys were read
// may hold such a value, and it must still import back. Pages the tasks tools own are left out.
func ImportWarnings(path, body string) []string {
	if bookOwned(path) {
		return nil
	}
	var out []string
	if err := factDays("", body); err != nil {
		var ce *callError
		if errors.As(err, &ce) {
			for _, i := range ce.issues {
				out = append(out, i.Field+": "+i.Problem+" (imported as it is; "+i.Fix+")")
			}
		}
	}
	return out
}
