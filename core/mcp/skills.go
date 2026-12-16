package mcp

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/memory"
	"kedalio/core/tasks"
)

// The skills area keeps what was learned while working and holds anywhere: one page a subject («project design»,
// «WhatsApp and Meta»), never a person, a client or a project. The page may name them and quote results («+20% on 10,000
// leads»): that is the proof a method works. It keeps no way to reach a person, no chat and no credential.
//
// The core runs no model. It compares words with the pages and projects it knows and looks for a few shapes (an address,
// a number, a chat line), so it catches a title that is a known name and the private data it recognises; whether a page
// really is about a subject, and whether a text is private in some other way, is the assistant's to judge, and the owner's
// to confirm.

// skillErrors is what is wrong with a page of the skills area; it asks for nothing of a page elsewhere.
func (s *Server) skillErrors(ctx context.Context, p, was, body string) ([]string, error) {
	if areaOf(p) != s.areas.Skills || tasks.IsLogPath(p) {
		return nil, nil
	}
	// a page that is not at this path yet is new here, whatever the caller passed as was: a page moved into the area, or
	// renamed inside it, is checked as a whole
	if cur, err := s.cfg.Memory.Get(ctx, p); err != nil {
		return nil, err
	} else if cur == nil {
		was = ""
	}
	var errs []string
	title := titleOf(p, body)
	// a title that was already there is not refused again, so a page can still be edited into shape
	if was == "" || norm(titleOf(p, was)) != norm(title) {
		if hit, name, err := s.entityNamed(ctx, title, nameOf(p)); err != nil {
			return nil, err
		} else if hit != "" {
			errs = append(errs, fmt.Sprintf("a skill is about a subject, not about a person, a client or a project, and «%s» is the name of %s. "+
				"Name the subject instead («project design», «WhatsApp and Meta») and cite the name in the text where it taught or ran the method",
				name, hit))
		}
	}
	// asked of a new page, and of one that had it; a page the area held without one stays editable
	if memory.FactsOf(body).Origin == "" && (was == "" || memory.FactsOf(was).Origin != "") {
		errs = append(errs, "a skill says where it comes from: `origin:` in the front matter, in a few words (the work that taught it, and that the owner confirmed it)")
	}
	// only what the write brings is refused: the same string already on the page stays
	had := privateHits(withoutFront(was))
	var kinds []string
	for _, h := range privateHits(withoutFront(body)) {
		if !slices.Contains(had, h) && !slices.Contains(kinds, h.kind) {
			kinds = append(kinds, h.kind)
		}
	}
	for _, kind := range kinds {
		errs = append(errs, "it contains "+kind+": a skill keeps no way to reach a person, no chat and no personal data. "+
			"Results and numbers are welcome; say what the method does, not who to call")
	}
	return errs, nil
}

// titleOf is a page's title, else its file name as words.
func titleOf(p, body string) string {
	if m := titleRe.FindStringSubmatch(strings.TrimSpace(withoutFront(body))); m != nil {
		return m[1]
	}
	return nameOf(p)
}

func norm(s string) string { return memory.NormName(s) }

// entityNamed is the page or project a title or file name is the name of, described in a few words, with the name that
// matched; "" when none. Only the whole name counts: «WhatsApp and Meta» is not «Meta».
func (s *Server) entityNamed(ctx context.Context, names ...string) (hit, name string, err error) {
	want := map[string]string{}
	for _, n := range names {
		if w := norm(n); w != "" {
			want[w] = n
		}
	}
	pages, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return "", "", err
	}
	for _, p := range pages {
		if p.Kind != memory.KindEntity || areaOf(p.Path) == s.areas.Skills {
			continue
		}
		for _, n := range append([]string{p.Title, entityFile(p.Path)}, p.Aka...) {
			if w, ok := want[norm(n)]; ok {
				return "the page " + p.Path, w, nil
			}
		}
	}
	if s.cfg.Ops != nil && s.cfg.Ops.Projects != nil {
		known, err := s.knownProjects(ctx)
		if err != nil {
			return "", "", err
		}
		for proj := range known {
			for _, n := range []string{path.Base(proj), proj} {
				if w, ok := want[norm(n)]; ok {
					return "the project " + proj, w, nil
				}
			}
		}
	}
	return "", "", nil
}

// entityFile is the name a page goes by in its folder: a card is named for its folder.
func entityFile(p string) string {
	dir, file := path.Split(strings.TrimSuffix(p, ".md"))
	if file == "card" && dir != "" {
		return path.Base(dir)
	}
	return file
}

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	// an international number starts with + and has nine to fifteen digits; an Italian mobile starts with 3 and
	// has ten. A thousands separator is a dot or a comma, never a space or a dash, so «10.000» and «1,000,000» are safe.
	phoneIntlRe = regexp.MustCompile(`(?:^|[^\w])\+\d[\d ()-]{6,}\d`)
	phoneItRe   = regexp.MustCompile(`\b3\d{2}[ -]?\d{3}[ -]?\d{4}\b`)
	ibanRe      = regexp.MustCompile(`(?i)\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){3,7}(?: ?[A-Z0-9]{1,4})?\b`)
	taxCodeRe   = regexp.MustCompile(`(?i)\b[A-Z]{6}\d{2}[A-EHLMPR-T]\d{2}[A-Z]\d{3}[A-Z]\b`)
	// a line of an exported chat: «12/10/2026, 14:32 - Anna: …», «[14:32] Anna: …», «<anna> …»
	chatLineRe = regexp.MustCompile(`(?m)^\s*(?:\[?\d{1,4}[/.]\d{1,2}[/.]\d{1,4},?\s+\d{1,2}[:.]\d{2}(?::\d{2})?(?:\s?[AP]M)?\]?\s*[-–]?\s*[^:\n]{1,40}:|\[\d{1,2}:\d{2}(?::\d{2})?\]\s*<?[^:>\n]{1,40}[:>])`)
)

// privateHit is one piece of private data found in a text: what kind it is and the text itself.
type privateHit struct{ kind, text string }

// privateHits are the pieces of private data the text shows, in plain words; only the shapes above are recognised, so a
// landline, a lower case-less variant or a chat in another shape pass, and the assistant has to look.
func privateHits(text string) []privateHit {
	var out []privateHit
	add := func(kind string, found ...string) {
		for _, f := range found {
			out = append(out, privateHit{kind, f})
		}
	}
	add("an e-mail address", emailRe.FindAllString(text, -1)...)
	add("a phone number", phones(text)...)
	add("a bank account or tax code", ibanRe.FindAllString(text, -1)...)
	add("a bank account or tax code", taxCodeRe.FindAllString(text, -1)...)
	if lines := chatLineRe.FindAllString(text, -1); len(lines) >= 3 {
		add("lines of a chat", lines...)
	}
	return out
}

// phones are the phone numbers of the text. An Italian mobile is not taken when digits, a dot or a comma come right
// before it (a figure like «1 300 123 4567» or «1.347.123.4567»).
func phones(text string) []string {
	var out []string
	for _, loc := range phoneItRe.FindAllStringIndex(text, -1) {
		i := loc[0]
		before := text[:i]
		if strings.HasSuffix(before, " ") && len(before) > 1 && before[len(before)-2] >= '0' && before[len(before)-2] <= '9' {
			continue
		}
		if i > 0 && strings.ContainsRune("0123456789.,", rune(text[i-1])) {
			continue
		}
		out = append(out, text[loc[0]:loc[1]])
	}
	for _, m := range phoneIntlRe.FindAllString(text, -1) {
		n := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				n++
			}
		}
		if n >= 9 && n <= 15 {
			out = append(out, m)
		}
	}
	return out
}
