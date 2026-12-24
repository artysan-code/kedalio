package mcp

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/tasks"
)

// What an agent learned, placed by the server: no model in
// the call, never refused for its shape. The page it goes to is, in order: the one `about` names; the page whose title
// the text names (the most specific, when it names several); the page nearest in meaning, when it is near enough;
// else the inbox, to be sorted. On a page it becomes one dated line of its notes section. A text that looks like a
// secret is the one thing refused: it is never stored, anywhere.

const (
	// minName: a title this short is a word, not a name: «App», «Note».
	minName = 4
	// nearFloor and belowPages: a text goes to the page nearest in meaning from a little under the account's «near»
	// between pages (a sentence sits further from a page than a page from another), never under the floor.
	nearFloor, belowPages = 0.5, 0.05
	embedWait             = 4 * time.Second
)

var (
	sectionRe = regexp.MustCompile(`^##\s`)
	nonWord   = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	whyTail   = regexp.MustCompile(`(?s)\s*[.:].*$`)
	blankTail = regexp.MustCompile(`\s+\n`)
)

// addNote is the body with line added at the end of its notes section (made at the end of the page when it has none).
func addNote(body, line, head string) string {
	lines := strings.Split(strings.TrimRight(body, " \t\r\n"), "\n")
	at := -1
	for i, l := range lines {
		if notesHead.MatchString(l) {
			at = i
			break
		}
	}
	if at < 0 {
		return strings.Join(lines, "\n") + "\n\n" + head + "\n\n" + line + "\n"
	}
	end := at + 1
	for i := at + 1; i < len(lines) && !sectionRe.MatchString(lines[i]); i++ {
		if strings.TrimSpace(lines[i]) != "" {
			end = i + 1
		}
	}
	lines = append(lines[:end], append([]string{line}, lines[end:]...)...)
	return strings.Join(lines, "\n") + "\n"
}

func words(s string) string { return strings.TrimSpace(nonWord.ReplaceAllString(fold(s), " ")) }

// namedIn is the most specific of the pages whose title, name or aka the text names as a whole word; episodes and short
// titles are not names.
func namedIn(text string, pages []memory.Info) string {
	t := " " + words(text) + " "
	best, bestLen := "", 0
	for _, p := range pages {
		for _, name := range append([]string{p.Title, nameOf(p.Path)}, p.Aka...) {
			n := words(name)
			if utf8.RuneCountInString(n) < minName || !strings.Contains(t, " "+n+" ") {
				continue
			}
			if l := utf8.RuneCountInString(n); best == "" || l > bestLen {
				best, bestLen = p.Path, l
			}
		}
	}
	return best
}

type remembered struct {
	Remembered string  `json:"remembered"`
	How        string  `json:"how"`
	Line       string  `json:"line"`
	Score      float64 `json:"score,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	// PageSays is what the page said already about the same thing, Hint what to do when it no longer holds
	PageSays []string `json:"page_says,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	// SaidBefore is the feature otherwise's (otherwise.go); rev is the page's revision this wrote
	SaidBefore []saidLine `json:"said_before,omitempty"`
	rev        int
}

// remember keeps a fact; the second value is the reasons it was refused.
func (s *Server) remember(ctx context.Context, said, about string) (*remembered, []string, error) {
	said = strings.TrimSpace(said)
	said = blankTail.ReplaceAllString(said, "\n")
	if said == "" {
		return nil, []string{"nothing to remember"}, nil
	}
	if n := utf8.RuneCountInString(said); n > maxRemember {
		return nil, []string{strconv.Itoa(n) + " characters: at most " + strconv.Itoa(maxRemember) + "; write a page instead"}, nil
	}
	if s.secret(said) {
		return nil, []string{"it looks like a secret (a password, a token): never in the memory; say where it is kept instead"}, nil
	}
	if spokenSecret(said) {
		return nil, []string{spokenWhy}, nil
	}
	now := time.Now()
	if s.waitsForOwner(ctx) {
		// a cloud client's fact waits in the inbox for the owner, whatever page it names or is near
		why := s.cloudWhy(ctx)
		if about = strings.TrimSpace(about); about != "" {
			why += "; about " + about
		}
		line := strings.ReplaceAll(said, "\n", " ")
		r, errs, err := s.appendLine(ctx, true, []string{line}, now, why)
		if err != nil || errs != nil {
			return nil, errs, err
		}
		return &remembered{Remembered: r.path, How: "inbox", Line: line, Reason: "a cloud client's facts wait in the inbox for the owner"}, nil, nil
	}
	all, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return nil, nil, err
	}
	var pages []memory.Info
	for _, p := range all {
		// a task is the tasks' own: a fact about it goes through tasks_save, never into its page by name
		if p.Kind != memory.KindEpisode && !isTask(p.Path) {
			pages = append(pages, p)
		}
	}
	one := strings.ReplaceAll(said, "\n", " ")
	day := tasks.DayOf(now, s.zone)

	type target struct {
		path, how string
		score     float64
	}
	var tgt *target
	why := ""
	if about = strings.TrimSpace(about); about != "" {
		resolve, err := s.cfg.Memory.Resolver(ctx)
		if err != nil {
			return nil, nil, err
		}
		aboutPath, err := s.pagePath(ctx, about)
		if err != nil {
			return nil, nil, err
		}
		p := resolve(about)
		if p == "" {
			p = resolve(strings.TrimSuffix(aboutPath, ".md"))
		}
		if p != "" && isTask(p) {
			return nil, []string{about + " is a task: write its notes with tasks_save"}, nil
		}
		project, err := s.projectOf(ctx, about)
		if err != nil {
			return nil, nil, err
		}
		// the owner has an area of their own: a page by their name (in the root, or none yet) is never where a fact goes
		ownerPlace := p == "" || !strings.Contains(p, "/")
		pageOf := ""
		forOwner := false
		if ownerPlace {
			if forOwner, pageOf, err = s.aboutOwner(ctx, about, pages); err != nil {
				return nil, nil, err
			}
		}
		// a project's facts go to its page, never to its card (replaced whole at each session) or a page outside its area
		forProject := project != "" && !forOwner && (p == "" || strings.HasSuffix(p, "/card.md"))
		path, title := aboutPath, strings.Join(strings.Fields(about), " ")
		switch {
		case forOwner:
			p = pageOf
			if p == "" {
				// none yet: theirs is made in their area, titled in the language of the installation
				title = s.lang().AboutMe
				if path, err = s.pagePath(ctx, s.areas.Self+"/"+title); err != nil {
					return nil, nil, err
				}
				// a page of that name that no longer says it is theirs still takes the fact
				if d, err := s.cfg.Memory.Get(ctx, path); err != nil {
					return nil, nil, err
				} else if d != nil {
					p = path
				}
			}
		case forProject:
			p = ""
			path = s.areas.Projects + "/" + project + ".md"
			if d, err := s.cfg.Memory.Get(ctx, path); err != nil {
				return nil, nil, err
			} else if d != nil {
				p = path
			} else if title, err = s.projectPageTitle(ctx, project); err != nil {
				return nil, nil, err
			}
		}
		if what := s.upkeepKeepsOutAs(ctx, p, path); what != "" {
			return nil, []string{"the upkeep does not write " + what + ": leave it to the owner"}, nil
		}
		switch {
		case p != "":
			tgt = &target{path: p, how: "about"}
		default:
			// a name with no page yet: the page is made, with the text as its first sentence
			r, n := utf8.DecodeRuneInString(title)
			body := "# " + string(unicode.ToUpper(r)) + title[n:] + "\n\n" + one + "\n"
			v, err := s.check(ctx, path, body, "", true, false)
			if err != nil {
				return nil, nil, err
			}
			if len(v.errors) == 0 {
				w, err := s.cfg.Memory.WriteAt(ctx, path, body, s.by(ctx), 0)
				if err != nil {
					return nil, nil, err
				}
				return &remembered{Remembered: path, How: "new", Line: one, rev: w.Rev}, nil, nil
			}
			why = "a page for " + about + " would not be made (" + whyTail.ReplaceAllString(v.errors[0], "") + ")"
		}
	}
	if tgt == nil {
		if named := namedIn(one, pages); named != "" {
			tgt = &target{path: named, how: "named"}
		}
	}
	if tgt == nil && s.cfg.Embedder != nil {
		// the text's vector, asked of the model once and only when needed; a model that does not answer leaves the names
		// and the inbox
		ectx, cancel := context.WithTimeout(ctx, embedWait)
		vecs, err := s.cfg.Embedder.Embed(ectx, []string{one})
		cancel()
		if err == nil && len(vecs) == 1 {
			near, err := s.cfg.Memory.NearThreshold(ctx)
			if err != nil {
				return nil, nil, err
			}
			path, w, err := s.cfg.Memory.NearestPage(ctx, search.Normalize(vecs[0]), s.cfg.Embedder.Model(), max(nearFloor, near-belowPages))
			if err != nil {
				return nil, nil, err
			}
			if path != "" {
				tgt = &target{path, "meaning", float64(int(w*1000+0.5)) / 1000}
			}
		}
	}
	reason := "no page names it or is near it in meaning"
	if why != "" {
		reason = why
	}
	if tgt != nil {
		cur, err := s.cfg.Memory.Get(ctx, tgt.path)
		if err != nil {
			return nil, nil, err
		}
		if cur != nil {
			if what := s.upkeepKeepsOutAs(ctx, cur.Path); what != "" {
				return nil, []string{"the upkeep does not write " + what + ": leave it to the owner"}, nil
			}
			line := "- " + one + " (" + day + ")"
			head := "## " + s.lang().NotesHead
			next := addNote(cur.Body, line, head)
			v, err := s.check(ctx, cur.Path, next, cur.Body, false, false)
			if err != nil {
				return nil, nil, err
			}
			if len(v.errors) == 0 {
				w, err := s.cfg.Memory.WriteAt(ctx, cur.Path, next, s.by(ctx), cur.Rev)
				if err != nil {
					return nil, nil, err
				}
				r := &remembered{Remembered: w.Path, How: tgt.how, Line: line, Score: tgt.score, rev: w.Rev}
				if r.PageSays = beside(cur.Body, cur.Title, one); len(r.PageSays) > 0 {
					r.Hint = "the page says this too: if the new line replaces it, take the old one out (memory_write op edit, find the old line)"
				}
				return r, nil, nil
			}
			// the reason is for the owner, in plain words: the rules' own message names «this page» in a link
			reason = cur.Path + " would not take it (" + whyTail.ReplaceAllString(v.errors[0], "") + ")"
		}
	}
	r, errs, err := s.appendLine(ctx, true, []string{one}, now, reason)
	if err != nil || errs != nil {
		return nil, errs, err
	}
	return &remembered{Remembered: r.path, How: "inbox", Line: one, Reason: reason}, nil, nil
}
