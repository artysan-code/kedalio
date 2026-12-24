package mcp

import (
	"context"
	"fmt"
	"strings"

	"kedalio/core/memory"
)

// The project card: one short page per project that answers «where were we?» without
// reading the repository. It lives at `<projects area>/<project path>/card.md`, carries `is: card` in its front matter
// and stays under cardWords. A session reads it at its start and replaces it at its end, always with the rev it read,
// so two sessions on the same project never overwrite each other silently.

// cardWords is the card's size, front matter left out: it is read at the start of every session, so it must stay cheap.
const cardWords = 150

func (s *Server) rawCardPath(project string) string {
	return s.areas.Projects + "/" + strings.Trim(project, "/") + "/card.md"
}

// cardPath is the path of a project's card: the one the old slug made when a card is there (a project named
// "Проект Alpha" had its card at projects/alpha/card.md), else the slug.
func (s *Server) cardPath(ctx context.Context, project string) (string, error) {
	return s.pagePath(ctx, s.rawCardPath(project))
}

// saveCard creates the card (base 0, or none when there is no card) or replaces it whole. A replace without the rev read,
// a stale rev and a card over the size are refused with what to do. The near-duplicate title check is skipped: every card
// is titled alike.
func (s *Server) saveCard(ctx context.Context, project, body string, base *int, keptIn []string) (any, error) {
	path, err := s.cardPath(ctx, project)
	if err != nil {
		return nil, err
	}
	cur, err := s.cfg.Memory.Get(ctx, path)
	if err != nil {
		return nil, err
	}
	have := 0
	if cur != nil {
		have = cur.Rev
	}
	if base == nil && cur == nil {
		base = &have // nothing is there to lose
	}
	if base == nil || have != *base {
		problem := fmt.Sprintf("the card changed meanwhile (now rev %d)", have)
		if base == nil {
			problem = fmt.Sprintf("the card is at rev %d, and a replace that did not read it would drop what it says", have)
		}
		// the current text rides along so the retry needs no read; it is the card itself, nothing else
		fix := fmt.Sprintf("the card does not exist yet: write it with base_rev %d", have)
		if cur != nil {
			fix = fmt.Sprintf("fold your change into the current card below and write again with base_rev %d. Current card:\n%s", have, cur.Body)
		}
		return nil, refusal("base_rev", problem, fix)
	}
	title := ""
	if cur != nil {
		title = cur.Title
	} else if title, err = s.projectPageTitle(ctx, project); err != nil {
		return nil, err
	}
	body = titled(body, title)
	n := pageWords(body) // the writer's words, not the line added below
	body = opened(body, project)
	if over(n, cardWords) {
		return nil, refusal("body", fmt.Sprintf("the card is %d words, the limit is %d: cut at least %d", n, cardWords, n-cardWords),
			"words per section: "+cardSectionWords(body)+". Keep Last time, Next (refs only), Urgent and Memory; drop detail that lives in the repository or the tasks")
	}
	fm := memory.FrontMatter(body)
	if fm["is"] != "card" || fm["kind"] == "" {
		body = memory.SetFrontMatter(body, memory.FMValue{Key: "kind", Value: "entity"}, memory.FMValue{Key: "is", Value: "card"})
	}
	r, v, err := s.writePage(ctx, path, body, base, true, keptIn)
	if err != nil {
		return nil, err
	}
	if r != nil && n > cardWords {
		r.Note = fmt.Sprintf("%d words: keep the card under %d, every session starts by reading it", n, cardWords)
	}
	if len(v.errors) > 0 {
		var issues []issue
		for _, e := range v.errors {
			issues = append(issues, issue{"body", e, "change the card so the rule is met"})
		}
		return nil, &callError{issues}
	}
	return r, nil
}

// cardSectionWords counts the words under each of the card's sections (a heading line naming it, heading, bold or
// plain), the words before the first one under «other»; the heading's own words count in its section.
func cardSectionWords(body string) string {
	names := []string{"Last time", "Next", "Urgent", "Memory"}
	counts := map[string]int{}
	cur := "other"
	for _, line := range strings.Split(withoutFront(body), "\n") {
		head := strings.ToLower(strings.Trim(strings.TrimSpace(line), "#*_: "))
		for _, n := range names {
			if head == strings.ToLower(n) {
				cur = n
			}
		}
		counts[cur] += len(wordRe.FindAllString(line, -1))
	}
	parts := make([]string, 0, 5)
	for _, n := range append(names, "other") {
		parts = append(parts, fmt.Sprintf("%s %d", n, counts[n]))
	}
	return strings.Join(parts, ", ")
}

// editedCard is a card's text with one passage replaced, for an edit that goes through the same checks as a write.
func editedCard(body, find, replace string) (string, error) {
	switch n := strings.Count(body, find); {
	case n == 0:
		return "", refusal("find", "the passage is not in the card", "give a passage that occurs exactly once")
	case n > 1:
		return "", refusal("find", "the passage occurs more than once", "give a passage that occurs exactly once")
	}
	return strings.Replace(body, find, replace, 1), nil
}
