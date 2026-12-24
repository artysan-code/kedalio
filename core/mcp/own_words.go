package mcp

import (
	"context"
	"strings"

	"kedalio/core/memory"
)

// withoutOthers is a text of a page without the lines that somebody else than the owner wrote on it: a client on the web,
// a named token. It is for what is put before a conversation with nobody asking (session_start, the plugin's hook), where
// a line that came from outside would stand among the owner's own words. The upkeep only rearranges what the owner wrote
// and leaves the web's entries alone, so its lines stay. A line older than the history that can be read has no author to
// name: it goes only from a page where others wrote.
func (s *Server) withoutOthers(ctx context.Context, path, text string) (string, error) {
	res, err := s.cfg.Memory.LineAuthors(ctx, path)
	if err != nil {
		return "", err
	}
	theirs, unknown := map[string]bool{}, map[string]bool{}
	for _, l := range res.Lines {
		switch line := strings.TrimSpace(l.Text); {
		case l.Unknown:
			unknown[line] = true
		case !memory.OwnerAuthor(l.By, s.cfg.By) && l.By != upkeepAuthor:
			theirs[line] = true
		}
	}
	if len(theirs) == 0 {
		return text, nil
	}
	var kept []string
	for _, l := range strings.Split(text, "\n") {
		if line := strings.TrimSpace(l); line == "" || !theirs[line] && !unknown[line] {
			kept = append(kept, l)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n")), nil
}
