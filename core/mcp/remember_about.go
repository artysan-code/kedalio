package mcp

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"kedalio/core/frontmatter"
	"kedalio/core/memory"
)

// What `about` of a remember can mean besides a page: the owner (whose facts belong in the owner's own area, never on a
// page by their name) and a project (whose facts belong on its page, never in its card, which is replaced whole at
// every session).

// target is where a fact about something goes: the page that is there, else the path and the title of the one to make.
// no is why it goes nowhere: it is a task's.
type target struct{ page, path, title, no string }

// aboutTarget is what `about` names, among pages (placeable) and the projects.
func (s *Server) aboutTarget(ctx context.Context, about string, pages []memory.Info) (target, error) {
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return target{}, err
	}
	aboutPath, err := s.pagePath(ctx, about)
	if err != nil {
		return target{}, err
	}
	p := resolve(about)
	if p == "" {
		p = resolve(strings.TrimSuffix(aboutPath, ".md"))
	}
	if p != "" && isTask(p) {
		return target{no: about + " is a task: write its notes with tasks_save"}, nil
	}
	// an old page of the web answers to its file name: a fact goes to its subject's page, not onto that record
	if isWebPage(p) {
		return target{no: about + " is a record of what a web chat said: name the subject's own page, or leave about out"}, nil
	}
	project, err := s.projectOf(ctx, about)
	if err != nil {
		return target{}, err
	}
	// the owner has an area of their own: a page by their name (in the root, or none yet) is never where a fact goes
	ownerPlace := p == "" || !strings.Contains(p, "/")
	pageOf := ""
	forOwner := false
	if ownerPlace {
		if forOwner, pageOf, err = s.aboutOwner(ctx, about, pages); err != nil {
			return target{}, err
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
				return target{}, err
			}
			// a page of that name that no longer says it is theirs still takes the fact
			if d, err := s.cfg.Memory.Get(ctx, path); err != nil {
				return target{}, err
			} else if d != nil {
				p = path
			}
		}
	case forProject:
		p = ""
		path = s.areas.Projects + "/" + project + ".md"
		if d, err := s.cfg.Memory.Get(ctx, path); err != nil {
			return target{}, err
		} else if d != nil {
			p = path
		} else if title, err = s.projectPageTitle(ctx, project); err != nil {
			return target{}, err
		}
	}
	return target{page: p, path: path, title: title}, nil
}

// ownerNames are the names the owner goes by, folded to words, with how far each is from the full name (0 the full name
// or the id, 1 the first name): the account's owner as the instance was set up, and the account's id.
func (s *Server) ownerNames() map[string]int {
	names := map[string]int{}
	full := words(s.cfg.Owner)
	if full != "" {
		names[full] = 0
		if first, _, ok := strings.Cut(full, " "); ok && utf8.RuneCountInString(first) >= 2 {
			names[first] = 1
		}
	}
	if me := words(s.cfg.Tasks.Me); me != "" {
		if _, ok := names[me]; !ok {
			names[me] = 0
		}
	}
	return names
}

// aboutOwner reports whether the text names the owner, and the page a fact about them goes to ("" when there is none).
// The owner is named as the full name, the first name or the account's id when the server was told the name; most are
// not, and then the owner's own pages say it: a page the first run made (about-<name>), or the main page, when its text
// opens with the name.
func (s *Server) aboutOwner(ctx context.Context, about string, pages []memory.Info) (bool, string, error) {
	want := words(about)
	main := s.ownerPage(pages)
	if _, ok := s.ownerNames()[want]; ok || slices.Contains(selfWords, want) || want == words(s.areas.Self) {
		return true, main, nil
	}
	if utf8.RuneCountInString(want) < 2 {
		return false, "", nil
	}
	for _, p := range pages {
		if n, ok := strings.CutPrefix(nameOf(p.Path), "about "); ok && areaOf(p.Path) == s.areas.Self && (words(n) == want || strings.HasPrefix(words(n), want+" ")) {
			return true, p.Path, nil
		}
	}
	if main == "" {
		return false, "", nil
	}
	d, err := s.cfg.Memory.Get(ctx, main)
	if err != nil || d == nil {
		return false, "", err
	}
	return opensWithName(d.Body, want), main, nil
}

// opensWithName reports whether a page's text, past its front matter and headings, begins with the name (folded to
// words), each of its words capitalised: «Alice Bianchi, born in…» opens with alice and with alice bianchi.
func opensWithName(body, name string) bool {
	for _, line := range strings.Split(frontmatter.Text(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		said, want := strings.Fields(line), strings.Fields(name)
		if len(said) < len(want) {
			return false
		}
		for i, w := range want {
			if r, _ := utf8.DecodeRuneInString(strings.TrimLeft(said[i], "*_")); words(said[i]) != w || !unicode.IsUpper(r) {
				return false
			}
		}
		return true
	}
	return false
}

// selfWords are how the owner names themself to an assistant, folded to words, in either language: «remember about
// me» is the owner's, and made a page «me» before (the example on the site's home did).
var selfWords = []string{"me", "myself", "the owner", "io", "me stesso", "il proprietario"}

// whoIAm are the titles, folded to words, of a main page that names nobody: in every language, the one remember
// gives the page it makes included.
var whoIAm = func() []string {
	titles := []string{"who i am"}
	for _, l := range memory.Languages() {
		titles = append(titles, words(l.AboutMe))
	}
	return titles
}()

// ownerPage is the owner's main page: of the pages in the owner's own area, the one that names the owner (its title,
// its aka or its file name, a leading «about-» left out), the full name before the first name; else the one that says
// who they are (whoIAm); else the short profile when it exists. "" when the owner has none: a page by the owner's name
// is not made.
func (s *Server) ownerPage(pages []memory.Info) string {
	names := s.ownerNames()
	for _, w := range whoIAm {
		if _, ok := names[w]; !ok {
			names[w] = 2
		}
	}
	best, bestRank := "", 99
	for _, p := range pages {
		if areaOf(p.Path) != s.areas.Self {
			continue
		}
		for _, n := range append([]string{p.Title, strings.TrimPrefix(nameOf(p.Path), "about ")}, p.Aka...) {
			rank, ok := names[words(n)]
			if !ok {
				continue
			}
			if rank < bestRank || rank == bestRank && (len(p.Path) < len(best) || len(p.Path) == len(best) && p.Path < best) {
				best, bestRank = p.Path, rank
			}
		}
	}
	if best != "" {
		return best
	}
	profile := s.profilePath()
	for _, p := range pages {
		if p.Path == profile {
			return profile
		}
	}
	return ""
}

// projectOf is the project's path (`personal/foo`) that about names, spelled with or without the projects area in front
// and in any case; "" when it names none. A project is known by its card, a place or a task.
func (s *Server) projectOf(ctx context.Context, about string) (string, error) {
	known, err := s.knownProjects(ctx)
	if err != nil {
		return "", err
	}
	t := strings.Trim(strings.ReplaceAll(strings.TrimSpace(about), "\\", "/"), "/")
	if len(t) >= 3 && strings.EqualFold(t[len(t)-3:], ".md") {
		t = t[:len(t)-3]
	}
	cands := []string{t}
	if rest, ok := cutPrefixFold(t, s.areas.Projects+"/"); ok {
		cands = append(cands, rest)
	}
	keys := make([]string, 0, len(known))
	for k := range known {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, c := range cands {
		for _, k := range keys {
			if strings.EqualFold(k, c) {
				return k, nil
			}
		}
	}
	return "", nil
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}

// projectPageTitle is how a project's new page is titled: its card's title unless that is only a path (this project's, or
// the one it had before a rename), else the last part of the slug, capitalised.
func (s *Server) projectPageTitle(ctx context.Context, project string) (string, error) {
	last := project[strings.LastIndex(project, "/")+1:]
	readable := strings.Join(strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(last)), " ")
	if c, err := s.cfg.Memory.Get(ctx, s.rawCardPath(project)); err != nil {
		return "", err
	} else if c != nil {
		t := strings.TrimSpace(c.Title)
		isPath := strings.Contains(t, "/") && !strings.Contains(t, " ")
		if t != "" && !isPath && !strings.EqualFold(t, last) {
			return t, nil
		}
	}
	return capital(readable), nil
}
