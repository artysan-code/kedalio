package memory

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"kedalio/core/frontmatter"
	"kedalio/core/memory/search"
)

// Finding is what one audit found: how many, and the first Cap of them as paths (or «page: link», or a collection's
// name), never a page's text.
type Finding struct {
	Name  string   `json:"name"`
	Count int      `json:"count"`
	Paths []string `json:"paths"`
	// More is set when Count is past the paths listed.
	More bool `json:"more,omitempty"`
}

// Audits is the audits' names, in the order Audit answers them.
var Audits = []string{"orphans", "broken_links", "too_long", "no_opening", "not_by_owner", "empty_collections",
	"uncited_documents", "rename_candidates"}

// AuditOpts says what an audit needs from outside the database.
type AuditOpts struct {
	// Owner is the author a page of the owner's own carries («owner» unless the core was given another).
	Owner string
	// MaxWords is how long a page of the area may be, as for Health.
	MaxWords func(area string) int
	// Cap is how many paths a finding lists; 20 when zero.
	Cap int
	// Index is where the collections and their documents are; nil leaves those audits empty.
	Index *search.Index
	// Light runs only the audits that read no page text (the paths, the link table, the authors, the collections), so a
	// client may ask for them often; the HeavyAudits are left out of the answer.
	Light bool
}

// HeavyAudits are the audits that read every page's text, which only `kedalio-core audit` runs.
var HeavyAudits = []string{"too_long", "no_opening", "uncited_documents"}

// OwnerAuthor reports whether by is the owner's own: the owner's author, or an OAuth client that was not narrowed: one on
// the web at full («[cloud]») or on a computer at full (no mark, as every page written before the mark existed). A named
// token is never the owner, whatever it is called.
func OwnerAuthor(by, owner string) bool {
	return by == owner || strings.HasPrefix(by, "oauth:") && !narrowed(by)
}

// narrowed is whether an author carries the mark of a client below full: it ends in a bracket, and not in «[cloud]»,
// which only says that a client at full is on the web.
func narrowed(by string) bool {
	return strings.HasSuffix(by, "]") && !strings.HasSuffix(by, " [cloud]")
}

// notPlain is what a first line may not start with, the rule memory_write applies to a new page (core/mcp/rules.go):
// a heading, a quote, a table, a list or a code block is not a sentence.
var notPlain = regexp.MustCompile("^\\s*([#>|-]|\\*|\\d+\\.|```)")

// HasOpening reports whether the page says, in the first line under its title, what it is: a plain line, not a heading,
// a list, a table, a quote or a code block. A page written before the rule, or by a tool that skips it, may have none.
func HasOpening(body string) bool {
	body = frontmatter.Text(body)
	first := true
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if first && strings.HasPrefix(line, "# ") {
			first = false
			continue
		}
		return !notPlain.MatchString(line)
	}
	return false
}

// distance is the edit distance between a and b.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// baseName is the last segment of a link target or a path, without «.md», lower case.
func baseName(p string) string {
	return strings.ToLower(mdExt.ReplaceAllString(path.Base(strings.Trim(p, "/")), ""))
}

// minRenameName is how short a link name can be and still be matched to a page by its look: «ab» is near every name.
const minRenameName = 5

// renameCandidate is the one page whose name is within two edits of the link's, "" when there is none or more than one:
// a link that probably names a page since renamed or mistyped.
func renameCandidate(target string, paths []string) string {
	want := baseName(target)
	if len([]rune(want)) < minRenameName {
		return ""
	}
	found := ""
	for _, p := range paths {
		if distance(want, baseName(p)) <= 2 {
			if found != "" {
				return ""
			}
			found = p
		}
	}
	return found
}

func finding(name string, all []string, limit int) Finding {
	f := Finding{Name: name, Count: len(all), Paths: []string{}}
	f.Paths = append(f.Paths, all[:min(len(all), limit)]...)
	f.More = len(all) > limit
	return f
}

// Audit runs the deterministic audits over the live pages: the pages nothing links to, links to nowhere, pages past
// their area's length, pages with no opening sentence, pages whose live version was not written by the owner,
// collections with no document, documents no page or task mentions, and the links to nowhere that name a page one or
// two edits away. The diary, the inbox and the views are not asked for an opening or an author: they are logs and
// seeds. It changes nothing and answers paths, never text. With Light set only the audits that read no page text run
// (the others are in HeavyAudits); the answer lists the findings of the audits that ran, in the order of Audits.
func (s *Store) Audit(ctx context.Context, o AuditOpts) ([]Finding, error) {
	limit := o.Cap
	if limit <= 0 {
		limit = 20
	}
	maxWords := o.MaxWords
	if maxWords == nil {
		maxWords = func(string) int { return int(^uint(0) >> 1) }
	}
	paths, orphans, brokenLinks, err := s.Graph(ctx, s.Areas)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "select path, by from docs where deleted = 0 and path not like 'tasks/%' order by path")
	if err != nil {
		return nil, err
	}
	var notOwner []string
	for rows.Next() {
		var p, by string
		if err := rows.Scan(&p, &by); err != nil {
			rows.Close()
			return nil, err
		}
		if s.isLog(areaOf(p)) {
			continue
		}
		if !OwnerAuthor(by, o.Owner) {
			notOwner = append(notOwner, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var broken, renames []string
	for _, b := range brokenLinks {
		broken = append(broken, b.Page+": "+b.Link)
		if c := renameCandidate(b.Link, paths); c != "" {
			renames = append(renames, b.Page+": "+b.Link+" -> "+c)
		}
	}
	var cols []search.Collection
	if o.Index != nil {
		if cols, err = o.Index.Collections(ctx); err != nil {
			return nil, err
		}
	}
	var empty []string
	for _, c := range cols {
		if c.Documents == 0 {
			empty = append(empty, c.Name)
		}
	}
	var tooLong, noOpening, uncited []string
	if !o.Light {
		if tooLong, noOpening, uncited, err = s.textAudits(ctx, o.Index, cols, maxWords); err != nil {
			return nil, err
		}
	}
	by := map[string][]string{"orphans": orphans, "broken_links": broken, "too_long": tooLong, "no_opening": noOpening,
		"not_by_owner": notOwner, "empty_collections": empty, "uncited_documents": uncited, "rename_candidates": renames}
	var out []Finding
	for _, name := range Audits {
		if o.Light && slices.Contains(HeavyAudits, name) {
			continue
		}
		out = append(out, finding(name, by[name], limit))
	}
	return out, nil
}

// isLog is the diary, the inbox and the views: pages that are written to, or made by the core, not by the owner.
func (s *Store) isLog(area string) bool {
	return area == "views" || area == s.Areas.Diary || area == s.Areas.Inbox
}

// textAudits are the audits that read every page's text, in one pass over it: pages past maxWords(area), pages with no
// opening sentence, and the live documents whose title no page or task holds. The pages are lower-cased into one
// string, once, that every title is looked for in; a collection's hub is left out of it, it lists its own documents.
func (s *Store) textAudits(ctx context.Context, ix *search.Index, cols []search.Collection, maxWords func(string) int) (tooLong, noOpening, uncited []string, err error) {
	hubs := map[string]bool{}
	docs := 0
	for _, c := range cols {
		hubs[c.Hub] = true
		docs += c.Documents
	}
	rows, err := s.db.QueryContext(ctx, "select path, body from docs where deleted = 0 order by path")
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	var corpus strings.Builder
	for rows.Next() {
		var p, body string
		if err := rows.Scan(&p, &body); err != nil {
			return nil, nil, nil, err
		}
		if docs > 0 && !hubs[p] {
			corpus.WriteString(strings.ToLower(body))
			corpus.WriteByte(0)
		}
		if strings.HasPrefix(p, "tasks/") {
			continue
		}
		if pageWords(body) > maxWords(areaOf(p)) {
			tooLong = append(tooLong, p)
		}
		if !s.isLog(areaOf(p)) && !HasOpening(body) {
			noOpening = append(noOpening, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	if docs == 0 {
		return tooLong, noOpening, nil, nil
	}
	text := corpus.String()
	for _, c := range cols {
		if c.Documents == 0 {
			continue
		}
		list, err := ix.Documents(ctx, c.ID, true)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, d := range list {
			title := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(d.Title, fileExt(d.Title))))
			if len([]rune(title)) >= minCitedTitle && !strings.Contains(text, title) {
				uncited = append(uncited, c.Name+" / "+d.Title)
			}
		}
	}
	return tooLong, noOpening, uncited, nil
}

// fileExts are the extensions of the files a document is made from.
var fileExts = map[string]bool{".md": true, ".markdown": true, ".txt": true, ".pdf": true, ".docx": true, ".doc": true,
	".html": true, ".htm": true, ".rtf": true, ".odt": true, ".csv": true, ".json": true}

// fileExt is the extension of a title that is a file name («setup.md»), "" for a title that has none or an unknown one:
// a document made from a file is titled by its name, and a page that cites it says «setup», not «setup.md»; «Report
// v2.0» stays whole.
func fileExt(title string) string {
	if e := path.Ext(title); fileExts[strings.ToLower(e)] {
		return e
	}
	return ""
}

// minCitedTitle is how short a document's title can be and still be looked for in the pages: a short one is a word
// every page holds.
const minCitedTitle = 4
