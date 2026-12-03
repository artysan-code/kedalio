package mcp

import (
	"context"
	"strings"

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
// front matter, so the rules about a note's title and lede do not apply; what any write must pass is the secret check.
func bookOwned(path string) bool {
	return (isTaskPath(path) && !tasks.IsLogPath(path)) || strings.HasPrefix(path, "views/")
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
	if bookOwned(path) {
		var reasons []string
		if s.newSecret("", body) {
			reasons = append(reasons, "it contains what looks like a secret: never in the memory")
		}
		if names := newSecretPairs("", body); len(names) > 0 {
			reasons = append(reasons, "it contains what looks like a credential ("+strings.Join(names, ", ")+" with a value)")
		}
		return ImportNew, reasons, nil
	}
	v, err := s.check(ctx, path, body, "", true, true)
	return ImportNew, v.errors, err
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
