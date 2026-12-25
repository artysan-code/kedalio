package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"kedalio/core/clip"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// The memory's tools. Collections and their documents are sources.go's.

const tasksOnly = "tasks/ pages belong to the tasks tools: use tasks_save"

var kinds = []string{"entity", "concept", "episode", "source"}

func (s *Server) memoryTools() []*tool {
	pathArg := str("path")
	cardArg := str("card", "project path")
	return []*tool{
		{
			name: protocol.ToolMemoryRecall, kind: read, upFront: true,
			scope: flat(levelRead), cloud: true, upkeep: true,
			description: "Look here before you answer about a person, a plan, a project, a past decision or what the user likes, also when the question sounds everyday: what the memory holds about it. The open tasks it is about come by title. mode search (limit, version: as of that version): matching pages and passages, with include_tasks the tasks' notes too.",
			schema: object(nil,
				str("query", "empty: who the owner is, what changed lately"),
				choice("mode", []string{"recall", "search"}),
				integer("budget", 300, 12000, "default 2000"),
				integer("limit", 1, 50),
				boolean("include_tasks"),
				str("version"),
				gated("asof", str("as_of", "YYYY-MM-DD"))),
			run: s.recall,
		},
		{
			name: protocol.ToolMemoryRead, kind: read,
			scope: flat(levelRead), cloud: true, upkeep: true,
			description: "A page (path) or project card (card), with rev (base_rev of a write) and links. rev: old version; history: list; authors: who wrote each line. Cut at max_chars; read on with offset or section. Once per session; for a subject memory_recall.",
			schema: object(nil, pathArg, cardArg, integer("rev", 1, 0), boolean("history"), boolean("authors"),
				integer("offset", 0, 0, "from character"),
				str("section", "part under this heading"),
				integer("max_chars", 0, 0, "default 4000; 0 all"),
				boolean("links", "list linking and related pages, else only counted")),
			run: s.readPage,
		},
		{
			name: protocol.ToolMemoryList, kind: read,
			scope: flat(levelRead), cloud: true, upkeep: true,
			description: "Pages (newest first, default), collections, documents, health (orphans, broken links, secrets), stats (counts, growth, audits), due (expired, to re-check).",
			schema: object(nil,
				choice("what", []string{"pages", "collections", "documents", "health", "stats", "due", "activity", "unanswered", "graph"}),
				str("folder"),
				choice("kind", kinds),
				integer("limit", 1, 1000),
				str("collection", "documents: id"),
				str("by", "activity: part of the client's name"),
				str("day", "activity: YYYY-MM-DD")),
			run: s.listPages,
		},
		{
			name: protocol.ToolMemoryWrite, kind: write, cloud: true, upkeep: true,
			// remember and a line in the inbox wait for the owner, so they are the inbox scope's; every other op, and
			// an append anywhere but exactly the inbox (the diary, and a value the enum does not know), needs full
			scope: by("op", map[string]level{"remember": levelInbox, "append": levelInbox, "write": levelFull,
				"edit": levelFull, "move": levelFull, "restore": levelFull},
				func(a protocol.MemoryWrite) string { return a.Op },
				func(a protocol.MemoryWrite) level {
					if a.Op == "append" && a.Where != "inbox" {
						return levelFull
					}
					return 0
				}),
			description: "Save what the user tells you, at once and unasked. remember: a fact, preference or decision they state, even in passing while asking for something else; the server places it. edit: replace a passage occurring once, for a line that no longer holds. write: a page whole (read first). append: timed line to diary or inbox. move: links follow. restore: a version. Never a password or a code.",
			schema: object([]string{"op"},
				choice("op", []string{"remember", "edit", "write", "append", "move", "restore"}),
				pathArg, cardArg,
				strings_("kept_in", "upkeep: pages the text went to"),
				str("body", "write: whole Markdown. A card: max 150 words: Last time, Next (refs only), Urgent, Memory"),
				integer("base_rev", 0, 0, "rev from memory_read, required to replace or write a card; 0 creates"),
				boolean("distinct", "write: similar title exists, other subject"),
				str("find", "edit: the passage"),
				str("replace", "edit: its replacement"),
				choice("where", []string{"diary", "diario", "inbox"}, "default diary"),
				str("text", "append: a line; remember: the fact"),
				str("about", "remember: always give it: a page or a name, me for the owner"),
				str("from", "move: the page"),
				str("to", "move: its new path"),
				integer("rev", 1, 0, "restore: the version")),
			run: s.writeMemory,
		},
		{
			name: protocol.ToolMemoryDelete, kind: destroy, upkeep: true,
			scope: by("what", map[string]level{"page": levelFull, "document": levelFull, "collection": levelFull},
				func(a protocol.MemoryDelete) string { return a.What }),
			description: "Remove a page (restorable with memory_write restore: its old versions stay), a document or a collection (final, ask the owner).",
			schema: object([]string{"what"},
				choice("what", []string{"page", "document", "collection"}),
				str("path", "page"),
				str("collection", "document: collection id"),
				str("id", "its id"),
				strings_("kept_in", "upkeep: pages the text went to")),
			run: s.deletePage,
		},
	}
}

// refused is the answer to a write the rules refuse: the reasons, for the writer to fix.
type refused struct {
	Refused bool      `json:"refused"`
	Errors  []string  `json:"errors"`
	Similar []pageRef `json:"similar,omitempty"`
}

func refuse(errs []string, similar ...pageRef) refused { return refused{true, errs, similar} }

func kindp(k memory.Kind) *string {
	if k == "" {
		return nil
	}
	s := string(k)
	return &s
}

func isTask(path string) bool {
	return isTaskPath(path) || isTaskPath(slugPath(path)) || isTaskPath(legacySlugPath(path))
}

func isTaskPath(path string) bool {
	p := strings.ToLower(strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(path), "\\", "/"), "/"))
	return strings.HasPrefix(p, "tasks/")
}

// isTaskBookPage is a path these tools refuse because the tasks tools own it: a task page. A task's log (an episode)
// may be edited here, so a summary can be written above its entries. A path is judged as spelled and as the memory
// reads it (slugPath folds accents, spaces and case), for the page written or removed is the one that reading finds.
func isTaskBookPage(path string) bool {
	one := func(p string) bool {
		return isTaskPath(p) && !tasks.IsLogPath(strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "/"))
	}
	return one(path) || one(slugPath(path)) || one(legacySlugPath(path))
}

// --- recall and search ---

var dottedTool = regexp.MustCompile(`\bmemory\.(search|recall|read|list|write|sources|delete)\b`)

// toolNames writes the memory's tools by the name they have here: a hub written by the old server says
// "memory.search", and there is no such tool (memory_recall, mode search). The page is kept as it was; this is how it
// is shown.
func toolNames(body string) string {
	return dottedTool.ReplaceAllStringFunc(body, func(m string) string {
		if m == "memory.search" {
			return "memory_recall"
		}
		return strings.Replace(m, ".", "_", 1)
	})
}

type recallPageOut struct {
	Path  string  `json:"path"`
	Title string  `json:"title"`
	Kind  *string `json:"kind,omitempty"`
	By    string  `json:"by,omitempty"`
	Body  string  `json:"body"`
	Cut   bool    `json:"cut,omitempty"`
	// Origin, Checked and Expired say what the page states of its source and standing; absent when it says none.
	Origin   string           `json:"origin,omitempty"`
	Checked  string           `json:"checked,omitempty"`
	Expired  string           `json:"expired,omitempty"`
	Passages []memory.Passage `json:"passages,omitempty"`
}

// recallRelatedOut is a page near the subject, by name only: what it says is a memory_read away, and its lede, the way
// it was reached and its passages were most of the answer's weight.
type recallRelatedOut struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// recallDocOut is a document's passage as recall shows it: what it is and says, not the ids of its place in the
// store (memory_recall mode search has them). A collection stands for the origin when the document has none.
type recallDocOut struct {
	Title   string `json:"title"`
	Origin  string `json:"origin,omitempty"`
	Section string `json:"section,omitempty"`
	Text    string `json:"text"`
}

const (
	// recallDocChars is the most characters of a document's passage in a recall, recallPageChars of a page's body:
	// memory_read has the rest.
	recallDocChars  = 400
	recallPageChars = memory.PageCharsMost
)

func (s *Server) recall(ctx context.Context, raw []byte) (any, error) {
	a, err := decode[protocol.MemoryRecall](raw)
	if err != nil {
		return nil, err
	}
	v, done, err := s.viewFor(ctx, a)
	if errors.Is(err, memory.ErrNothingYet) {
		return s.nothingYet(a), nil
	}
	if err != nil {
		return nil, err
	}
	defer done()
	if a.Mode == "search" {
		return s.search(ctx, a, v)
	}
	ans, err := v.mem.Recall(ctx, a.Query, memory.RecallOptions{
		Index: v.idx, Budget: a.Budget, Embedder: v.emb,
		TaskGroups: v.groups, Now: v.now, Zone: s.zone, Weights: s.cfg.RecallWeights, Trace: s.cfg.RecallTrace,
	})
	if err != nil {
		return nil, err
	}
	out := recallOut{Query: ans.Query, Pages: []recallPageOut{}, Related: []recallRelatedOut{}, Documents: []recallDocOut{},
		Tokens: ans.Tokens, Meaning: ans.Meaning, Notes: ans.Notes, AsOf: v.asOf}
	for _, d := range ans.Documents {
		out.Documents = append(out.Documents, recallDocOut{Title: d.Title, Origin: cmp.Or(d.Origin, d.Collection), Section: d.Section,
			Text: clip.Words(d.Text, recallDocChars)})
	}
	cutPage := false
	for _, p := range ans.Pages {
		body, cut := toolNames(p.Body), p.Cut
		if c, _ := clip.WindowJSON(body, 0, recallPageChars); utf8.RuneCountInString(c) < utf8.RuneCountInString(body) {
			body, cut = c, true
		}
		cutPage = cutPage || cut
		out.Pages = append(out.Pages, recallPageOut{p.Path, p.Title, kindp(p.Kind), s.shownAuthor(p.By), body, cut, p.Origin, p.Checked, p.Expired, p.Passages})
	}
	if cutPage {
		out.Notes = append(out.Notes, "a page marked cut goes on: memory_read has it whole")
	}
	for _, r := range ans.Related {
		out.Related = append(out.Related, recallRelatedOut{r.Path, r.Title})
	}
	// the floor that says "nothing relevant" is a judgment on a few signals: when it is wrong the question is answered by
	// nothing, so the search's best three go along, said to be a last resort
	if len(out.Pages) == 0 && slices.Contains(out.Notes, "nothing relevant") && s.cfg.Search != nil {
		if found, _, err := s.searchPages(ctx, v, a.Query, 3, ""); err == nil && len(found) > 0 {
			out.Nearest = found
			out.Notes = append(out.Notes, "nearest by search, weak: read them before trusting")
		}
	}
	s.webInRecall(ctx, &out) // of a past day too: who said it does not change
	// what was said and is on no page yet; a past day has no inbox of today's
	answered := false
	if v.asOf == "" {
		if answered, err = s.addWaiting(ctx, a.Query, &out); err != nil {
			return nil, err
		}
	}
	// no answer: the floor said so, or nothing came up at all
	if slices.Contains(out.Notes, "nothing relevant") || (a.Query != "" && len(out.Pages)+len(out.Documents)+len(out.Related) == 0) {
		if v.asOf == "" && !answered {
			noteOf(ctx).unanswered(a.Query)
		}
	}
	s.fitRecall(&out, a.Budget)
	// said last: the budget's cut counts the notes it has, these are not cut
	out.Notes = append(out.Notes, v.notes...)
	// after the cut too: the tasks never take a page's place. A past day has none: they are today's
	if v.asOf == "" {
		s.withTasks(ctx, a.Query, a.IncludeTasks, &out)
	}
	if a.Query != "" && !answered && len(out.Pages)+len(out.OpenTasks) == 0 {
		out.Notes = append(out.Notes, s.byWordsAlone(ctx, v, out.Meaning)...)
	}
	// a past day has no reminders: the tasks asked about are today's
	if v.asOf == "" {
		out.Reminders = s.remindersFor(ctx, a.Query, out.Pages)
	}
	return out, nil
}

// byWordsAlone is what an answer that found no page says of how it looked, when it looked by words alone: a question in
// another language than the pages', or in other words, finds nothing, and «nothing» was read as «it is not known». Not
// said of a memory with nothing in it, nor of a past day.
func (s *Server) byWordsAlone(ctx context.Context, v view, meaning bool) []string {
	if meaning || v.asOf != "" {
		return nil
	}
	pages, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return nil
	}
	if !slices.ContainsFunc(pages, func(p memory.Info) bool { return areaOf(p.Path) != "views" && !isTask(p.Path) }) {
		if open, err := s.cfg.Tasks.OpenTitles(ctx); err != nil || len(open) == 0 {
			return nil
		}
	}
	return []string{"words are matched as written, and this memory is written in " + s.lang().Name + ": before you say that it is not known, " +
		"ask again with fewer words, in " + s.lang().Name + ", or see the pages with memory_list and what is to do with tasks_list"}
}

// recallOut is memory_recall's answer.
type recallOut struct {
	Query     string             `json:"query"`
	Pages     []recallPageOut    `json:"pages"`
	Related   []recallRelatedOut `json:"related"`
	Documents []recallDocOut     `json:"documents"`
	Tokens    int                `json:"tokens"`
	Meaning   bool               `json:"meaning"`
	Notes     []string           `json:"notes,omitempty"`
	Nearest   []foundOut         `json:"nearest,omitempty"`
	// Waiting are the inbox entries that match the question (recall_waiting.go)
	Waiting []waitingOut `json:"waiting,omitempty"`
	// OpenTasks are the open tasks the question is about, one line each (recall_tasks.go)
	OpenTasks []string `json:"open_tasks,omitempty"`
	// AsOf is the day and zone of a past day's answer (the feature asof); absent for the live memory
	AsOf string `json:"as_of,omitempty"`
	// Reminders are the open tasks about the pages above, only while the feature reminders is on (reminders.go).
	Reminders []tasks.Reminder `json:"reminders,omitempty"`
}

// maxBudget is the most tokens memory_recall answers with whatever the caller asks: 12000 was 48k characters into the
// caller's context.
const maxBudget = 4000

// charsPerToken is what a token of the budget is worth in characters of the answer as sent.
const charsPerToken = 4

// fitRecall holds the answer to its budget as it is sent. The memory counts tokens on the text of what it packs; the
// answer is that text in JSON, escaped and indented, and ran 20% over (9.5k characters for the default 2000 tokens).
// So the answer is measured as rendered, and over budget it loses its related pages, then its documents, then the end
// of its pages, and says so.
func (s *Server) fitRecall(out *recallOut, budget int) {
	budget = max(300, min(cmp.Or(budget, 2000), maxBudget))
	limit := budget * charsPerToken
	size := func() int {
		text, err := s.render(out)
		if err != nil {
			return 0
		}
		return utf8.RuneCountInString(text)
	}
	if size() <= limit {
		return
	}
	// the note that says what was cut takes room too
	limit -= 300
	related, documents, cutPages := 0, 0, 0
	for n := size(); n > limit; n = size() {
		switch {
		case len(out.Related) > 0:
			out.Related = out.Related[:len(out.Related)-1]
			related++
		case len(out.Documents) > 0:
			out.Documents = out.Documents[:len(out.Documents)-1]
			documents++
		// the best of what waits stays: it may be the only answer
		case len(out.Waiting) > 1:
			out.Waiting = out.Waiting[:len(out.Waiting)-1]
		case len(out.Pages) > 0:
			last := &out.Pages[len(out.Pages)-1]
			enc, _ := json.Marshal(last.Body)
			target := len(enc) - 2 - (n - limit) - 20
			if target < 400 && len(out.Pages) > 1 {
				out.Pages = out.Pages[:len(out.Pages)-1]
				cutPages++
				continue
			}
			target = max(target, 200)
			if len(enc)-2 <= target {
				// nothing left to take from the body: what is over is the page's passages and fields
				if len(last.Passages) == 0 {
					return
				}
				last.Passages = nil
				continue
			}
			last.Body, _ = clip.WindowJSON(last.Body, 0, target)
			last.Cut = true
		default:
			return
		}
	}
	var what []string
	if related > 0 {
		what = append(what, fmt.Sprintf("%d related pages", related))
	}
	if documents > 0 {
		what = append(what, fmt.Sprintf("%d documents", documents))
	}
	if cutPages > 0 {
		what = append(what, fmt.Sprintf("%d pages", cutPages))
	}
	cut := "cut to the budget of " + strconv.Itoa(budget) + " tokens"
	if len(what) > 0 {
		cut += ", left out: " + strings.Join(what, ", ")
	}
	out.Notes = append(out.Notes, cut+"; a bigger budget (up to "+strconv.Itoa(maxBudget)+") or memory_read has the rest")
}

const (
	// searchCitations is the most passages shown for one search result, citationChars the most characters of each:
	// a result is told apart by its title and a line or two, memory_read has the page.
	searchCitations = 2
	citationChars   = 200
	// searchChars is the most characters a search answer carries; results past it are counted, not sent.
	searchChars = 6000
)

type citationOut struct {
	Text    string         `json:"text"`
	At      map[string]any `json:"at,omitempty"`
	Section string         `json:"section,omitempty"`
}

// foundOut is a page, a document or a task the search found: a page has a path, a document its id and collection.
type foundOut struct {
	Path       string        `json:"path,omitempty"`
	Title      string        `json:"title"`
	By         string        `json:"by,omitempty"`
	Document   string        `json:"document,omitempty"`
	Collection string        `json:"collection,omitempty"`
	Origin     string        `json:"origin,omitempty"`
	Version    *string       `json:"version,omitempty"`
	Superseded bool          `json:"superseded,omitempty"`
	Citations  []citationOut `json:"citations,omitempty"`
	Excerpt    string        `json:"excerpt,omitempty"`
}

func (s *Server) search(ctx context.Context, a protocol.MemoryRecall, v view) (any, error) {
	if err := needs("mode search", f("query", a.Query)); err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit == 0 {
		limit = 10
	}
	results, ans, err := s.searchPages(ctx, v, a.Query, limit, a.Version)
	if err != nil {
		return nil, err
	}
	if a.IncludeTasks {
		found, err := s.searchTasks(ctx, v.book, a.Query, limit)
		if err != nil {
			return nil, err
		}
		results = append(results, found...)
	}
	var paths []string
	for _, r := range results {
		paths = append(paths, r.Path)
	}
	ans.Notes = append(ans.Notes[:len(ans.Notes):len(ans.Notes)], s.webNotes(ctx, paths)...)
	// a search narrowed to a version that finds nothing is no unanswered question
	if len(results) == 0 && a.Version == "" && v.asOf == "" {
		noteOf(ctx).unanswered(a.Query)
	}
	if len(results) == 0 && a.Version == "" {
		ans.Notes = append(ans.Notes[:len(ans.Notes):len(ans.Notes)], s.byWordsAlone(ctx, v, ans.Meaning)...)
	}
	out := struct {
		Results []foundOut `json:"results"`
		Meaning bool       `json:"meaning"`
		AsOf    string     `json:"as_of,omitempty"`
		Notes   []string   `json:"notes,omitempty"`
	}{results, ans.Meaning, v.asOf, append(ans.Notes[:len(ans.Notes):len(ans.Notes)], v.notes...)}
	size := func() int {
		text, err := s.render(out)
		if err != nil {
			return 0
		}
		return utf8.RuneCountInString(text)
	}
	// the note that says what was left out takes room too
	left := 0
	for size() > searchChars-200 && len(out.Results) > 1 {
		out.Results = out.Results[:len(out.Results)-1]
		left++
	}
	if left > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d results left out to keep the answer within %d characters: a narrower query or a lower limit shows them, memory_read a page in full", left, searchChars))
	}
	return out, nil
}

// searchPages is the search's results as the tools show them.
func (s *Server) searchPages(ctx context.Context, v view, query string, limit int, version string) ([]foundOut, search.Answer, error) {
	ans, err := v.idx.Search(ctx, query, search.Options{Limit: limit, Embedder: v.emb, Version: version})
	if err != nil {
		return nil, ans, err
	}
	results := []foundOut{}
	var paths []string
	for _, r := range ans.Results {
		if r.Document == nil {
			paths = append(paths, r.Path)
		}
	}
	// one query for the whole answer; an author that cannot be read is left unsaid, the page itself is still shown
	authors, _ := v.mem.AuthorsOf(ctx, paths)
	for _, r := range ans.Results {
		if r.Document == nil && s.by(ctx) == upkeepAuthor && isWebPage(r.Path) {
			continue // kept from the upkeep, as in a recall (webInRecall)
		}
		o := foundOut{Path: r.Path, Title: r.Title, Citations: []citationOut{}}
		if d := r.Document; d != nil {
			v := d.Version
			o = foundOut{Title: r.Title, Document: d.ID, Collection: d.Collection, Origin: d.Origin, Version: &v,
				Superseded: d.Superseded, Citations: []citationOut{}}
		}
		if r.Document == nil {
			o.By = s.shownAuthor(authors[r.Path])
		}
		for _, c := range r.Citations[:min(len(r.Citations), searchCitations)] {
			o.Citations = append(o.Citations, citationOut{Text: around(c.Text, query), At: locatorOut(c.At), Section: c.Context})
		}
		results = append(results, o)
	}
	return results, ans, nil
}

// around is a passage cut to citationChars where the question's words are, at the start of a line: a section of notes is
// many facts, and cut from its beginning it showed the first ones and hid the one that matched, so the reader took the page
// for a miss. The window that holds most of the words wins, the first of equals.
func around(text, query string) string {
	if utf8.RuneCountInString(text) <= citationChars {
		return strings.Join(strings.Fields(text), " ")
	}
	terms := memory.QuestionTerms(query)
	lines := strings.Split(text, "\n")
	best, most := 0, 0
	for i := range lines {
		window := clip.Words(strings.Join(lines[i:], " "), citationChars)
		if n := memory.Holds(window, terms); n > most {
			best, most = i, n
		}
	}
	cut := clip.Words(strings.Join(lines[best:], "\n"), citationChars)
	if best > 0 {
		cut = "… " + cut
	}
	return cut
}

// searchTasks: the tasks whose title or text hold every word of the query, most recently changed first. A task is not in
// the search index; the task book finds them by its own query.
func (s *Server) searchTasks(ctx context.Context, book *tasks.Book, query string, limit int) ([]foundOut, error) {
	terms := wordRe.FindAllString(strings.ToLower(query), -1)
	if len(terms) == 0 {
		return nil, nil
	}
	all, err := book.List(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b tasks.Task) int { return cmp.Compare(b.Updated, a.Updated) })
	named := make([]tasks.Titled, len(all))
	for i, t := range all {
		named[i] = tasks.Titled{Title: t.Title}
	}
	asked, index := stems(query), titlesOf(named)
	type hit struct {
		tasks.Task
		score float64
	}
	var hits []hit
	for i, t := range all {
		text := strings.ToLower(t.Ref + " " + t.Title + " " + t.Notes)
		score := index.near(asked, index.words[i])
		// every word of the question somewhere in the task, or most of them in its title
		if score >= hintOfTask || !slices.ContainsFunc(terms, func(w string) bool { return !strings.Contains(text, w) }) {
			hits = append(hits, hit{t, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	var out []foundOut
	for _, h := range hits[:min(len(hits), limit)] {
		// found in the very text the excerpt is cut from: an offset in `text` would point elsewhere in it
		shown, at := h.Notes+" "+h.Title, -1
		for _, w := range terms {
			if at = strings.Index(strings.ToLower(shown), w); at >= 0 {
				break
			}
		}
		if at < 0 || at > len(shown) { // the word is in the ref only (or lower-casing changed a length)
			at = 0
		}
		out = append(out, foundOut{Path: "tasks/" + h.ID + ".md", Title: h.Title, Excerpt: excerpt([]rune(shown), len([]rune(shown[:at])))})
	}
	return out, nil
}

func excerpt(r []rune, at int) string {
	from := max(0, min(at, len(r))-60)
	return strings.Join(strings.Fields(string(r[from:min(len(r), from+180)])), " ")
}

// --- read and list ---

// linkOut is an outgoing link that does not fit a bare path: one with a relation, or whose target is no page.
type linkOut struct {
	Path    string `json:"path,omitempty"`
	Target  string `json:"target,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Rel     string `json:"rel,omitempty"`
}

type relatedOut struct {
	From string `json:"from"`
	Rel  string `json:"rel"`
}

// readLinks is the most entries memory_read gives in each of its link lists; the rest is counted in links.more.
const readLinks = 30

// isLogPath is a page that piles up under a project: a task, a task's log, a diary day or week.
func (s *Server) isLogPath(p string) bool {
	return strings.HasPrefix(p, "tasks/") || strings.HasPrefix(p, s.areas.Diary+"/")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// pagesFirst is the paths with those that are not logs first, each part in its order.
func pagesFirst(paths []string, isLog func(string) bool) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if !isLog(p) {
			out = append(out, p)
		}
	}
	for _, p := range paths {
		if isLog(p) {
			out = append(out, p)
		}
	}
	return out
}

// pathOf is the page a call is about: its path, or the card of its project.
func (s *Server) pathOf(ctx context.Context, path, card string) (string, error) {
	if path == "" && card == "" {
		return "", needs("this call", field{"path or card", true})
	}
	if path != "" {
		return path, nil
	}
	return s.cardPath(ctx, card)
}

// find is a page by its path, else by the name a link would use.
func (s *Server) find(ctx context.Context, path string) (*memory.Doc, error) {
	d, err := s.cfg.Memory.Get(ctx, path)
	if err != nil || d != nil {
		return d, err
	}
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return nil, err
	}
	if p := resolve(strings.TrimSuffix(path, ".md")); p != "" {
		if s.by(ctx) == upkeepAuthor && isWebPage(p) {
			return nil, nil // webKeptFrom saw the name in the call, not the page it stands for
		}
		return s.cfg.Memory.Get(ctx, p)
	}
	// a title, as the write of it would path it
	return s.getPage(ctx, path)
}

func (s *Server) readPage(ctx context.Context, raw []byte) (any, error) {
	a, err := decode[protocol.MemoryRead](raw)
	if err != nil {
		return nil, err
	}
	path, err := s.pathOf(ctx, a.Path, a.Card)
	if err != nil {
		return nil, err
	}
	if a.History {
		h, err := s.cfg.Memory.History(ctx, path)
		if err != nil {
			return nil, err
		}
		type version struct {
			Path string    `json:"path"`
			Rev  int       `json:"rev"`
			At   string    `json:"at"`
			By   string    `json:"by"`
			Op   memory.Op `json:"op"`
		}
		versions := []version{}
		for _, e := range h {
			versions = append(versions, version{e.Path, e.Rev, e.At, e.By, e.Op})
		}
		return map[string]any{"path": path, "versions": versions}, nil
	}
	if a.Authors {
		return s.readAuthors(ctx, a, path)
	}
	if a.Rev > 0 {
		r, err := s.cfg.Memory.Revision(ctx, path, a.Rev)
		if err != nil {
			return nil, err
		}
		if r == nil {
			return nil, clientErrorf("no version %d of %s", a.Rev, path)
		}
		body, cut, err := pieceOf(r.Body, a)
		if err != nil {
			return nil, err
		}
		return struct {
			Path string    `json:"path"`
			Rev  int       `json:"rev"`
			At   string    `json:"at"`
			By   string    `json:"by"`
			Op   memory.Op `json:"op"`
			Body string    `json:"body"`
			*bodyCut
		}{r.Path, r.Rev, r.At, r.By, r.Op, body, cut}, nil
	}
	// A card is one project's page: found by name, a project with none would get another project's card.
	var d *memory.Doc
	if a.Path == "" {
		d, err = s.cfg.Memory.Get(ctx, path)
		if err == nil && d == nil {
			return nil, clientErrorf("project %s has no card yet: create it with memory_write op write", a.Card)
		}
	} else {
		d, err = s.find(ctx, path)
	}
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, clientErrorf("no document %s: search for it with memory_recall, or list a folder with memory_list", path)
	}
	l, err := s.cfg.Memory.Links(ctx, d.Path, nil)
	if err != nil {
		return nil, err
	}
	links := struct {
		// Out is the pages linked to: the path as a string, an object when it has a relation or resolves to no page.
		Out []any `json:"out"`
		// Back and Related are lists with links true, else their counts.
		Back    any `json:"back"`
		Related any `json:"related"`
		// More counts what was left out of each list past readLinks, when anything was.
		More map[string]int `json:"more,omitempty"`
	}{Out: []any{}}
	var related []relatedOut
	for _, o := range l.Out {
		switch {
		case o.Path == "":
			links.Out = append(links.Out, linkOut{Target: o.Target, Missing: true, Rel: o.Rel})
		case o.Rel != "":
			links.Out = append(links.Out, linkOut{Path: o.Path, Rel: o.Rel})
		default:
			links.Out = append(links.Out, o.Path)
		}
	}
	for _, r := range l.Related {
		related = append(related, relatedOut{r.From, r.Rel})
	}
	// a project's page is linked back by every task and diary day it ever had: 200 paths in one read, all of it into the
	// reader's context; the pages that are not tasks or days go first, and the rest is a count
	back := pagesFirst(l.Back, s.isLogPath)
	slices.SortStableFunc(related, func(a, b relatedOut) int {
		return cmp.Compare(btoi(s.isLogPath(a.From)), btoi(s.isLogPath(b.From)))
	})
	more := map[string]int{}
	if n := len(links.Out) - readLinks; n > 0 {
		links.Out, more["out"] = links.Out[:readLinks], n
	}
	if a.Links {
		if n := len(back) - readLinks; n > 0 {
			back, more["back"] = back[:readLinks], n
		}
		if n := len(related) - readLinks; n > 0 {
			related, more["related"] = related[:readLinks], n
		}
		links.Back, links.Related = append([]string{}, back...), append([]relatedOut{}, related...)
	} else {
		links.Back, links.Related = len(back), len(related)
	}
	if len(more) > 0 {
		links.More = more
	}
	body, cut, err := pieceOf(toolNames(d.Body), a)
	if err != nil {
		return nil, err
	}
	by := s.shownAuthor(d.By)
	return struct {
		Path  string  `json:"path"`
		Title string  `json:"title"`
		Kind  *string `json:"kind,omitempty"`
		// By is the author of the live revision when it is not the owner.
		By      string `json:"by,omitempty"`
		Body    string `json:"body"`
		Rev     int    `json:"rev"`
		Updated string `json:"updated"`
		Links   any    `json:"links"`
		*bodyCut
	}{d.Path, d.Title, kindp(d.Kind), by, body, d.Rev, d.Updated, links, cut}, nil
}

// readBudget is the most characters of a page's body one memory_read answer carries unless max_chars says otherwise.
const readBudget = 4000

// bodyCut says the body is a piece of the page (cut to the cap, from an offset or one section) and how to get the rest.
type bodyCut struct {
	Truncated string `json:"truncated"`
	Total     int    `json:"total_chars"`
	Offset    int    `json:"offset"`
	Next      int    `json:"next_offset,omitempty"`
	Section   string `json:"section,omitempty"`
	// Sections are the page's headings with their offsets, when the body stopped short, to choose a section from.
	Sections []clip.Heading `json:"sections,omitempty"`
}

// pieceOf is the part of a page's body a read answers with: the whole of it when it fits the cap, else a piece, with
// the cut said. offset and section choose the piece; max_chars 0 lifts the cap.
func pieceOf(body string, a protocol.MemoryRead) (string, *bodyCut, error) {
	src, section := body, ""
	if a.Section != "" {
		b, _, ok := clip.Section(body, a.Section)
		if !ok {
			var titles []string
			for _, h := range clip.Headings(body) {
				titles = append(titles, strconv.Quote(h.Title))
			}
			if len(titles) > maxSections {
				titles = append(titles[:maxSections], "…")
			}
			return "", nil, clientErrorf("no section %q in %s (none, or more than one has that title): its headings are %s",
				a.Section, a.Path+a.Card, strings.Join(titles, ", "))
		}
		src, section = b, strings.TrimSpace(a.Section)
	}
	room := readBudget
	if a.MaxChars != nil {
		room = max(*a.MaxChars, 0)
	}
	piece, c := clip.WindowJSON(src, a.Offset, room)
	if !c.Cut && a.Offset == 0 && section == "" {
		return piece, nil, nil
	}
	cut := &bodyCut{Total: c.Total, Offset: c.Offset, Section: section}
	switch {
	case c.Cut:
		cut.Next = c.Next
		cut.Sections = clip.Headings(body)
		cut.Sections = cut.Sections[:min(len(cut.Sections), maxSections)]
		cut.Truncated = fmt.Sprintf("truncated, %d characters in total, characters %d-%d shown: memory_read again with offset %d "+
			"for the rest, section for one part by its heading, or max_chars 0 for all of it", c.Total, c.Offset, c.Next, c.Next)
	case section != "":
		cut.Truncated = fmt.Sprintf("only the section %q, %d characters (the page has more)", section, c.Total)
	default:
		cut.Truncated = fmt.Sprintf("from character %d to the end, %d characters in total", c.Offset, c.Total)
	}
	return piece, cut, nil
}

// listLimit is how many documents of a collection memory_list shows unless a limit says otherwise; pagesLimit how many
// pages (the newest ones: a longer list is asked for with a limit, and the answer says there is more).
const (
	listLimit  = 50
	pagesLimit = 20
)

// maxSections is how many of a page's headings a cut answer lists.
const maxSections = 40

func (s *Server) listPages(ctx context.Context, raw []byte) (any, error) {
	a, err := decode[protocol.MemoryList](raw)
	if err != nil {
		return nil, err
	}
	switch a.What {
	case "collections":
		return s.listCollections(ctx)
	case "documents":
		return s.listDocuments(ctx, a.Collection, a.Limit)
	case "health":
		return s.health(ctx)
	case "stats":
		return s.stats(ctx)
	case "due":
		return s.due(ctx, a.Folder, a.Limit)
	case "activity", "unanswered":
		return s.listActivity(ctx, a)
	case "graph":
		return s.listGraph(ctx, a.Folder, a.Limit)
	}

	prefix := strings.Trim(a.Folder, "/")
	if prefix != "" {
		prefix += "/"
	}
	limit := a.Limit
	if limit == 0 {
		// A list with no folder measured about 15,800 tokens at 200 pages, more than every MCP server of a session.
		limit = pagesLimit
	}
	infos, err := s.cfg.Memory.List(ctx, prefix, memory.ListOpts{Limit: limit, Kind: memory.Kind(a.Kind)})
	if err != nil {
		return nil, err
	}
	type docOut struct {
		Path    string  `json:"path"`
		Title   string  `json:"title"`
		Kind    *string `json:"kind,omitempty"`
		Rev     int     `json:"rev"`
		Updated string  `json:"updated"`
	}
	docs := []docOut{}
	for _, i := range infos {
		if s.by(ctx) == upkeepAuthor && isWebPage(i.Path) {
			continue
		}
		docs = append(docs, docOut{i.Path, i.Title, kindp(i.Kind), i.Rev, i.Updated})
	}
	folder := prefix
	if folder == "" {
		folder = "/"
	}
	out := map[string]any{"folder": folder, "documents": docs}
	if len(docs) == limit {
		out["more"] = fmt.Sprintf("only the newest %d: name a folder, or pass a limit up to 1000", limit)
	}
	return out, nil
}

// health is the memory against its rules: pages nothing links to, links to pages that do not exist, pages too long.
func (s *Server) health(ctx context.Context) (any, error) {
	h, err := s.cfg.Memory.Health(ctx, s.areas, s.maxWords, s.secretKinds)
	if err != nil {
		return nil, err
	}
	type broken struct {
		Page string `json:"page"`
		Link string `json:"link"`
	}
	type long struct {
		Page  string `json:"page"`
		Words int    `json:"words"`
	}
	b, l := []broken{}, []long{}
	for _, x := range h.BrokenLinks {
		b = append(b, broken{x.Page, x.Link})
	}
	for _, x := range h.TooLong {
		l = append(l, long{x.Page, x.Words})
	}
	// the secrets are paths only: the text stays where it is, for the owner to read and decide
	return map[string]any{"pages": h.Pages, "orphans": h.Orphans, "broken_links": b, "too_long": l,
		"secrets": h.Secrets, "secret_kinds": h.SecretKinds}, nil
}

// statsPaths is how many paths a client gets per audit: enough to start from, the rest is `kedalio-core audit`'s. The
// audits that read every page's text (memory.HeavyAudits) are not run for a client, the answer names them in left_to_cli.
const statsPaths = 3

// statsLimits keep the answer short: the longest areas, pages and weeks only (the terminal gives the defaults).
var statsLimits = memory.StatsLimits{Areas: 8, Largest: 3, Weeks: 6}

// stats is the memory in numbers and the deterministic audits' findings: counts, sizes and paths, never a page's text.
// An audit with nothing found is only named, under clean.
func (s *Server) stats(ctx context.Context) (any, error) {
	st, err := s.cfg.Memory.Stats(ctx, s.cfg.Search, statsLimits)
	if err != nil {
		return nil, err
	}
	found, err := s.cfg.Memory.Audit(ctx, memory.AuditOpts{Owner: s.cfg.By, Cap: statsPaths, Index: s.cfg.Search, Light: true})
	if err != nil {
		return nil, err
	}
	audits, clean := []memory.Finding{}, []string{}
	for _, f := range found {
		if f.Count == 0 {
			clean = append(clean, f.Name)
			continue
		}
		audits = append(audits, f)
	}
	return map[string]any{"stats": st, "audits": audits, "clean": clean, "left_to_cli": memory.HeavyAudits}, nil
}

// --- write ---

type written struct {
	Written string `json:"written"`
	Rev     int    `json:"rev"`
	Title   string `json:"title"`
	// Note says a limit was passed by little: the write was taken, the next one can put it right
	Note string `json:"note,omitempty"`
	// SaidBefore is the feature otherwise's (otherwise.go)
	SaidBefore []saidLine `json:"said_before,omitempty"`
}

// writePage writes a page by the memory's rules: what memory_write op write does. The reasons come in the verdict
// when a rule refuses it; a base that is no longer the page's is an error.
func (s *Server) writePage(ctx context.Context, path, body string, base *int, distinct bool, keptIn []string) (*written, verdict, error) {
	p, err := s.pagePath(ctx, path)
	if err != nil {
		return nil, verdict{}, err
	}
	cur, err := s.cfg.Memory.Get(ctx, p)
	if err != nil {
		return nil, verdict{}, err
	}
	if cur != nil && areaOf(p) == s.areas.Inbox {
		return nil, verdict{errors: []string{p + " is only added to: use memory_write op append"}}, nil
	}
	if cur != nil && areaOf(p) == s.areas.Diary && !s.isWeekPath(p) {
		if e := diaryRewriteErrors(cur.Body, body); len(e) > 0 {
			return nil, verdict{errors: e}, nil
		}
	}
	if !s.isLog(areaOf(p)) && !tasks.IsLogPath(p) {
		title := pathTitle(p)
		if cur != nil && cur.Title != "" {
			title = cur.Title
		}
		body = titled(body, title)
	}
	if err := factDays(bodyOf(cur), body); err != nil {
		return nil, verdict{}, err
	}
	v, err := s.check(ctx, p, body, bodyOf(cur), cur == nil, distinct)
	if err != nil || len(v.errors) > 0 {
		return nil, v, err
	}
	if cur != nil {
		if err := s.survives(ctx, p, cur.Body, body, keptIn); err != nil {
			return nil, v, err
		}
	}
	var d *memory.Doc
	if base == nil {
		d, err = s.cfg.Memory.Write(ctx, p, body, s.by(ctx))
	} else {
		d, err = s.cfg.Memory.WriteAt(ctx, p, body, s.by(ctx), *base)
	}
	if err != nil {
		return nil, v, err
	}
	s.markWeek(ctx, p, body)
	return &written{Written: d.Path, Rev: d.Rev, Title: d.Title, Note: s.longNote(p, body)}, v, nil
}

// writeMemory is memory_write: the operation, then the feature otherwise's notice on what it answered.
func (s *Server) writeMemory(ctx context.Context, raw []byte) (any, error) {
	res, err := s.writeMemoryOp(ctx, raw)
	if err != nil {
		return res, err
	}
	return s.withSaidBefore(ctx, raw, res), nil
}

func (s *Server) writeMemoryOp(ctx context.Context, raw []byte) (any, error) {
	a, err := decode[protocol.MemoryWrite](raw)
	if err != nil {
		return nil, err
	}
	if s.by(ctx) == upkeepAuthor {
		if err := capList("kept_in", a.KeptIn); err != nil {
			return nil, err
		}
	}
	if err := s.checkWrite(ctx, a); err != nil {
		return nil, err
	}
	switch a.Op {
	case "write":
		if err := needs("op write", f("body", a.Body)); err != nil {
			return nil, err
		}
		if a.Card != "" {
			return s.saveCard(ctx, a.Card, a.Body, a.BaseRev, a.KeptIn)
		}
		path, err := s.pathOf(ctx, a.Path, a.Card)
		if err != nil {
			return nil, err
		}
		if isTaskBookPage(path) {
			return refuse([]string{tasksOnly}), nil
		}
		r, v, err := s.writePage(ctx, path, a.Body, a.BaseRev, a.Distinct, a.KeptIn)
		if err != nil {
			return nil, err
		}
		if len(v.errors) > 0 {
			return refuse(v.errors, v.similar...), nil
		}
		return r, nil
	case "edit":
		return s.editPage(ctx, a)
	case "append":
		if err := needs("op append", f("text", a.Text)); err != nil {
			return nil, err
		}
		if n := len([]rune(a.Text)); n > 1000 {
			return nil, refusal("text", fmt.Sprintf("%d characters: at most 1000", n), "one line; a longer text is a page")
		}
		why := ""
		if s.waitsForOwner(ctx) {
			why = s.cloudWhy(ctx)
		}
		r, errs, err := s.appendLine(ctx, a.Where == "inbox", []string{a.Text}, time.Now(), why)
		if err != nil {
			return nil, err
		}
		if errs != nil {
			return refuse(errs), nil
		}
		return map[string]any{"added": r.path, "rev": r.rev}, nil
	case "move":
		return s.movePage(ctx, a)
	case "restore":
		if err := needs("op restore", field{"rev", a.Rev == 0}); err != nil {
			return nil, err
		}
		// a restore puts back a whole older body: nothing checks that what the page holds now survives it
		if s.by(ctx) == upkeepAuthor {
			return refuse([]string{"restore is the owner's: the upkeep does not restore pages"}), nil
		}
		path, err := s.pathOf(ctx, a.Path, a.Card)
		if err != nil {
			return nil, err
		}
		// the old body goes through the same rules as a write: it may hold a word the owner's keep page blocks since
		old, err := s.cfg.Memory.Revision(ctx, path, a.Rev)
		if err != nil {
			return nil, err
		}
		cur, err := s.cfg.Memory.Get(ctx, path)
		if err != nil {
			return nil, err
		}
		// a revision that is not there is Restore's to answer
		if old != nil {
			if v, err := s.check(ctx, path, old.Body, bodyOf(cur), cur == nil, false); err != nil || len(v.errors) > 0 {
				if err != nil {
					return nil, err
				}
				return refuse(v.errors), nil
			}
		}
		d, err := s.cfg.Memory.Restore(ctx, path, a.Rev, s.by(ctx))
		if err != nil {
			return nil, err
		}
		return map[string]any{"restored": d.Path, "from": a.Rev, "rev": d.Rev}, nil
	case "remember":
		if err := needs("op remember", f("text", a.Text)); err != nil {
			return nil, err
		}
		r, errs, err := s.remember(ctx, a.Text, a.About)
		if err != nil {
			return nil, err
		}
		if errs != nil {
			return refuse(errs), nil
		}
		return r, nil
	}
	return nil, refusal("op", "unknown", "use write, edit, append, move, restore or remember")
}

func (s *Server) editPage(ctx context.Context, a protocol.MemoryWrite) (any, error) {
	if err := needs("op edit", f("find", a.Find), field{"replace", false}); err != nil {
		return nil, err
	}
	if a.Card != "" {
		cardPath, err := s.cardPath(ctx, a.Card)
		if err != nil {
			return nil, err
		}
		cur, err := s.cfg.Memory.Get(ctx, cardPath)
		if err != nil {
			return nil, err
		}
		if cur == nil {
			return nil, refusal("card", "no card yet", "create it with op write")
		}
		body, err := editedCard(cur.Body, a.Find, a.Replace)
		if err != nil {
			return nil, err
		}
		// the passage was found once in the card as it is now: that is the rev an edit starts from when none is given
		base := a.BaseRev
		if base == nil {
			base = &cur.Rev
		}
		return s.saveCard(ctx, a.Card, body, base, a.KeptIn)
	}
	path, err := s.pathOf(ctx, a.Path, a.Card)
	if err != nil {
		return nil, err
	}
	if isTaskBookPage(path) {
		return refuse([]string{tasksOnly}), nil
	}
	d, err := s.getPage(ctx, path)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, clientErrorf("no document %s", path)
	}
	if isTaskBookPage(d.Path) {
		return refuse([]string{tasksOnly}), nil
	}
	if s.isLog(areaOf(d.Path)) {
		return refuse([]string{d.Path + " is only added to: use memory_write op append"}), nil
	}
	switch n := strings.Count(d.Body, a.Find); {
	case n == 0:
		return nil, clientErrorf("the passage is not in the document: read it again")
	case n > 1:
		return nil, clientErrorf("the passage occurs %d times: include more context", n)
	}
	next := strings.Replace(d.Body, a.Find, a.Replace, 1)
	if err := factDays(d.Body, next); err != nil {
		return nil, err
	}
	v, err := s.check(ctx, d.Path, next, d.Body, false, false)
	if err != nil {
		return nil, err
	}
	if len(v.errors) > 0 {
		return refuse(v.errors), nil
	}
	if err := s.survives(ctx, d.Path, d.Body, next, a.KeptIn); err != nil {
		return nil, err
	}
	base := d.Rev
	if a.BaseRev != nil {
		base = *a.BaseRev
	}
	w, err := s.cfg.Memory.WriteAt(ctx, d.Path, next, s.by(ctx), base)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"edited": w.Path, "rev": w.Rev}
	if note := s.longNote(w.Path, next); note != "" {
		out["note"] = note
	}
	if strings.TrimSpace(a.Replace) == "" {
		s.sayItStays(ctx, out)
	}
	return out, nil
}

// sayItStays tells, where something was taken out, that the old versions still have it, and how the owner ends that: «delete
// it everywhere» was answered with «done» while anyone could read it back. Only the owner's own clients take things out.
func (s *Server) sayItStays(ctx context.Context, out map[string]any) {
	if s.cfg.Forget == "" || s.policyOf(ctx) != nil || s.by(ctx) == upkeepAuthor {
		return
	}
	out["still_there"] = "the old versions keep it and can be read. If the owner wanted it gone for good, do not say that it is: tell them this, and give them " +
		"the command to run themselves in a terminal, which asks for the text, says how often it is there and asks for their yes: " + s.cfg.Forget
}

func (s *Server) movePage(ctx context.Context, a protocol.MemoryWrite) (any, error) {
	if err := needs("op move", f("from", a.From), f("to", a.To)); err != nil {
		return nil, err
	}
	if isTask(a.From) || isTask(a.To) {
		return refuse([]string{tasksOnly}), nil
	}
	d, err := s.getPage(ctx, a.From)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, clientErrorf("no document %s", a.From)
	}
	dest, err := s.pagePath(ctx, a.To)
	if err != nil {
		return nil, err
	}
	if isTaskBookPage(d.Path) || isTask(dest) {
		return refuse([]string{tasksOnly}), nil
	}
	// the inbox and the diary's days are written by append only: a move would rewrite or leave a record
	for _, p := range []string{d.Path, dest} {
		if s.isLog(areaOf(p)) && !s.isWeekPath(p) {
			return refuse([]string{p + " is a log (the inbox or a diary day): it is only added to, never moved"}), nil
		}
	}
	if ex, err := s.cfg.Memory.Get(ctx, dest); err != nil {
		return nil, err
	} else if ex != nil {
		return nil, clientErrorf("%s exists already", dest)
	}
	v, err := s.check(ctx, dest, d.Body, d.Body, false, false)
	if err != nil {
		return nil, err
	}
	if len(v.errors) > 0 {
		return refuse(v.errors), nil
	}
	// the pages that link here, found before the move while their links still resolve to the old path
	links, err := s.cfg.Memory.Links(ctx, d.Path, nil)
	if err != nil {
		return nil, err
	}
	resolveOld, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return nil, err
	}
	type rewrite struct{ src, body string }
	var rewritten []rewrite
	for _, src := range links.Back {
		b, err := s.cfg.Memory.Get(ctx, src)
		if err != nil {
			return nil, err
		}
		if b == nil {
			continue
		}
		// a page that links here only through an aka does not change: it is neither written nor counted
		body := relink(b.Body, d.Path, dest, resolveOld)
		if body == b.Body {
			continue
		}
		if s.by(ctx) == upkeepAuthor {
			// a protected page is not the upkeep's to rewrite, so the move is not made
			if what := s.upkeepKeepsOut(src); what != "" {
				return nil, refusal("from", "moving it would rewrite "+what+" ("+src+") that links to it",
					"leave this move to the owner; the upkeep does not write that page")
			}
		}
		rewritten = append(rewritten, rewrite{src, body})
	}
	if s.by(ctx) == upkeepAuthor {
		// the call was counted as one write, but the relink writes every page it changes too
		if err := s.upkeepWithinCap(ctx, len(rewritten)); err != nil {
			return nil, err
		}
	}
	wrote, err := s.cfg.Memory.Write(ctx, dest, d.Body, s.by(ctx))
	if err != nil {
		return nil, err
	}
	if err := s.cfg.Memory.Remove(ctx, d.Path, s.by(ctx)); err != nil {
		return nil, err
	}
	// recorded, so that who wrote each line can be followed to the old page; a failure to record only leaves them unknown
	_ = s.cfg.Memory.RecordMove(ctx, dest, wrote.Rev, d.Path, d.Rev)
	// the page has moved by now: a link that cannot be followed is reported, not turned into a failed move
	updated := []string{}
	var notUpdated []string
	for _, r := range rewritten {
		src := r.src
		if src == d.Path {
			src = dest
		}
		cur, err := s.cfg.Memory.Get(ctx, src)
		if err == nil && cur != nil && cur.Body != r.body {
			_, err = s.cfg.Memory.WriteAt(ctx, cur.Path, r.body, s.by(ctx), cur.Rev)
		}
		switch {
		case err != nil:
			notUpdated = append(notUpdated, r.src+" ("+err.Error()+")")
		case cur == nil:
			notUpdated = append(notUpdated, r.src+" (the page is gone)")
		default:
			updated = append(updated, r.src)
		}
	}
	out := map[string]any{"moved": d.Path, "to": dest, "links_updated": updated}
	if len(notUpdated) > 0 {
		out["links_not_updated"] = notUpdated
	}
	return out, nil
}

func (s *Server) deletePage(ctx context.Context, raw []byte) (any, error) {
	a, err := decode[protocol.MemoryDelete](raw)
	if err != nil {
		return nil, err
	}
	if s.by(ctx) == upkeepAuthor {
		if err := capList("kept_in", a.KeptIn); err != nil {
			return nil, err
		}
	}
	if a.What != "page" && s.by(ctx) == upkeepAuthor {
		return nil, refusal("what", "the upkeep deletes pages only", "use what page")
	}
	switch a.What {
	case "page":
		if err := needs("what page", f("path", a.Path)); err != nil {
			return nil, err
		}
		if isTask(a.Path) {
			return refuse([]string{tasksOnly}), nil
		}
		path := a.Path
		if s.by(ctx) == upkeepAuthor {
			if what := s.upkeepKeepsOut(a.Path); what != "" {
				return nil, refusal("path", "the upkeep does not delete "+what, "leave it to the owner; it is not part of a nightly job")
			}
			if err := s.upkeepWithinCap(ctx, 0); err != nil {
				return nil, err
			}
			// the check needs the page: found as editPage finds it, and that path is the one removed, so the check
			// and the removal are of one page
			cur, err := s.getPage(ctx, a.Path)
			if err != nil {
				return nil, err
			}
			if cur != nil {
				path = cur.Path
				if what := s.upkeepKeepsOut(path); what != "" {
					return nil, refusal("path", "the upkeep does not delete "+what, "leave it to the owner; it is not part of a nightly job")
				}
				if isTaskBookPage(path) || isTask(path) {
					return refuse([]string{tasksOnly}), nil
				}
				if s.isLogDay(path) {
					return refuse([]string{path + " is a log (the inbox or a diary day): the upkeep does not delete it"}), nil
				}
				if err := s.survives(ctx, cur.Path, cur.Body, "", a.KeptIn); err != nil {
					return nil, err
				}
			}
		}
		if err := s.cfg.Memory.Remove(ctx, path, s.by(ctx)); err != nil {
			return nil, err
		}
		out := map[string]any{"removed": path}
		s.sayItStays(ctx, out)
		return out, nil
	default:
		return s.deleteSource(ctx, a)
	}
}

// today is the account's day, YYYY-MM-DD: the zone decides it, the pinned clock stands in for the time when a run sets one.
func (s *Server) today() string {
	now := s.cfg.Now
	if now.IsZero() {
		now = time.Now()
	}
	return now.In(s.zone).Format("2006-01-02")
}

// due is memory_list what=due: the pages past their `until` and the ones to check again, most overdue first, at most limit
// of each (pagesLimit when none). Like health it names pages only, so a cloud client and the upkeep may ask.
func (s *Server) due(ctx context.Context, folder string, limit int) (any, error) {
	prefix := strings.Trim(folder, "/")
	if prefix != "" {
		prefix += "/"
	}
	if limit == 0 {
		limit = pagesLimit
	}
	d, err := s.cfg.Memory.Due(ctx, prefix, s.today())
	if err != nil {
		return nil, err
	}
	out := map[string]any{"expired": d.Expired[:min(limit, len(d.Expired))], "to_check": d.ToCheck[:min(limit, len(d.ToCheck))]}
	if e, c := len(d.Expired)-limit, len(d.ToCheck)-limit; e > 0 || c > 0 {
		out["more"] = fmt.Sprintf("left out: %d expired, %d to check; pass a limit up to 1000, or name a folder", max(e, 0), max(c, 0))
	}
	return out, nil
}
