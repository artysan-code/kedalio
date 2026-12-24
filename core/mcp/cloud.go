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
	"unicode"
	"unicode/utf8"

	"kedalio/core/frontmatter"
	"kedalio/core/memory"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// A cloud client is an OAuth client registered with a redirect off this machine: claude.ai's connector (its chats,
// Projects, cloud Claude Code sessions), ChatGPT's. It is the owner talking, or another person they connected (personOf),
// behind the owner's passkey at consent, but where no local hook guards what it writes and a model may follow what it
// read in a page or a mail. The server cannot tell the two apart, so it does not try: it reads everything, works on the
// tasks, and writes for real, but only on the web's own pages (below), so that the worst a hostile page can do is add
// lines that say where they came from, on pages that can be thrown away (docs/adr/0015-the-web-writes-beside.md).

// The tools a cloud client can call (cloudMay, derived from tool.cloud in scope.go) are the only ones its tools/list
// shows: everything that reads, the tasks' save, the memory's write (whose ops cloudWrite limits). Deleting, the
// sources, the upkeep, the links and the settings' writes stay the owner's, on a local client.

const cloudMayList = "memory_recall, memory_read, memory_list, memory_write (remember; edit, write and restore on the web's own pages; append to the inbox), tasks_brief, tasks_list, tasks_get, tasks_save, session_start, settings_get"

// cloudWhyPrefix starts the why line of an inbox entry a cloud client left: the mark the upkeep and session_start
// read. Nothing else writes a why that starts so: the other reasons are remember's, in its own words.
const cloudWhyPrefix = "cloud: "

// tokenWhyPrefix is the same mark for an ingest token's line; nothing else writes a why that starts so either.
const tokenWhyPrefix = "token: "

// cloudWhy is the why line of a cloud client's inbox entry: who left it, and that it is the owner's to place.
func (s *Server) cloudWhy(ctx context.Context) string {
	// an ingest token is no cloud client: its mark says whose line it is, and is still the mark the upkeep reads
	if s.policyOf(ctx) == ingestPolicy {
		return tokenWhyPrefix + "from " + strings.TrimPrefix(s.by(ctx), namedAuthorPrefix) + ", waits for the owner"
	}
	// a token keeps its marker: an OAuth client and a token may both be named alice
	from := strings.TrimPrefix(s.by(ctx), "oauth:")
	// the trust mark says what the client is; the line already says «cloud»
	from = strings.TrimSuffix(from, " [cloud]")
	if name, ok := strings.CutPrefix(from, namedAuthorPrefix); ok {
		from = "token " + name
	}
	return cloudWhyPrefix + "from " + from + ", waits for the owner"
}

// whyFrom is who a cloud client's or an ingest token's why line says left the entry.
func whyFrom(text string) string {
	t := strings.TrimSpace(text)
	rest, token := strings.CutPrefix(t, tokenWhyPrefix)
	if !token {
		rest = strings.TrimPrefix(t, cloudWhyPrefix)
	}
	from, _, _ := strings.Cut(strings.TrimPrefix(rest, "from "), ", waits for")
	if token {
		return strings.TrimSpace("token " + from)
	}
	// a client picks its own name: one that leaves nothing here must not pass for the owner's own entry
	return cmp.Or(strings.TrimSpace(from), "a cloud client")
}

// isCloudWhy is whether the text of a why line (after «why:») is a cloud client's mark.
func isCloudWhy(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, strings.TrimSpace(cloudWhyPrefix)) || strings.HasPrefix(t, strings.TrimSpace(tokenWhyPrefix))
}

// cloudWrite is what memory_write allows a cloud client before the op runs: remember, append to the inbox and, on the
// web's own pages, edit, write and restore. A line of its own that reads «why: …» is refused: an entry keeps one why
// line, and one the client wrote would push out the server's mark.
func (s *Server) cloudWrite(ctx context.Context, a protocol.MemoryWrite) error {
	web := s.webChat(ctx)
	switch {
	case a.Op == "remember":
	case a.Op == "append" && a.Where == "inbox":
		for i, l := range strings.Split(strings.TrimSpace(a.Text), "\n") {
			if i > 0 && whyLine.MatchString(strings.TrimSpace(l)) {
				return refusal("text", "a line starting «why:» is the server's", "write the reason in the entry's own words")
			}
		}
	case a.Op == "append":
		return refusal("where", "a cloud client appends only to the inbox, where the owner places what it said",
			"keep the fact with op remember, or pass where inbox")
	case web && a.Card == "" && (a.Op == "edit" || a.Op == "write" || a.Op == "restore"):
		if err := s.webJudge(ctx, a); err != nil {
			return err
		}
	default:
		return refusal("op", a.Op+" is not for a cloud client", "keep what was said with op remember and about")
	}
	if web {
		return s.webWithinCap(ctx)
	}
	return nil
}

// cloudTask is what tasks_save allows a cloud client: anything but a repeat, which makes a task come back by itself,
// worked_by, which hands a task to an agent or a run, and steps_promote, which makes tasks the owner did not see.
func cloudTask(q protocol.TasksSave) error {
	if q.Repeat != nil {
		return refusal("repeat", "a cloud client does not make tasks repeat", "leave repeat out; the owner sets it from a local client")
	}
	if q.WorkedBy != nil {
		return refusal("worked_by", "a cloud client does not assign work to agents or runs", "leave worked_by out")
	}
	if len(q.StepsPromote) > 0 {
		return refusal("steps_promote", "a cloud client does not make tasks out of steps", "leave steps_promote out; the owner promotes from a local client")
	}
	return nil
}

// --- the web's own pages ---

// The web writes beside the owner's pages, never in them. What it says of people/bob.md goes to web/people/bob.web.md: a
// page of its own, of kind `source` (a record of what was said, which the upkeep neither merges nor splits), one line a
// fact, each with where it came from and the day. Three things a stranger's text could otherwise use are closed by the
// page's place and name:
//   - no session reads it by itself: session_start loads pages of me/, skills/ and cards, none is under web/;
//   - it takes no name of the owner's: a [[link]] and an `about` go by file name, and «bob.web» is nobody's;
//   - it links nowhere: only the server writes its one link, to the page it goes with.
// The exception is the owner's to make: a folder of people/ they open (openRooms).

const (
	webArea   = "web" // the same word in every language
	webSuffix = ".web"
	// webWriteCap is how many changes one cloud client may make to the memory in 24 hours, as upkeepWriteCap: more is
	// not a person talking, and what a hostile page can leave to clean up stays small.
	webWriteCap = 200
	// webTitle is the longest name a subject gives a page of the web.
	webTitle = 80
)

var (
	webMoreRe = regexp.MustCompile(`\` + webSuffix + `-\d+$`)
	marks     = strings.NewReplacer("<!--", "", "-->", "", "[[", "", "]]", "")
	unmarked  = strings.NewReplacer("[", "", "]", "", "#", "", "|", "", "<", "", ">", "", "*", "", "`", "")
)

// webText is what the server writes on the web's pages, by the memory's language: from marks a line and a title, lede
// opens the page, beside names the page it goes with ({page}), origin is its front matter's.
type webText struct{ from, lede, beside, origin string }

var webWords = map[string]webText{
	"en": {"from the web", "Said in web chats, one line at a time.", "It goes with {page}.", "a web chat"},
	"it": {"dal web", "Detto nelle chat sul web, una riga alla volta.", "Va insieme a {page}.", "una chat sul web"},
	"es": {"desde la web", "Dicho en chats de la web, una línea cada vez.", "Va junto a {page}.", "un chat de la web"},
	"fr": {"depuis le web", "Dit dans des conversations sur le web, une ligne à la fois.", "Va avec {page}.", "une conversation sur le web"},
	"de": {"aus dem Web", "In Web-Chats gesagt, Zeile für Zeile.", "Gehört zu {page}.", "ein Web-Chat"},
	"pt": {"da web", "Dito em conversas na web, uma linha de cada vez.", "Acompanha {page}.", "uma conversa na web"},
}

func (s *Server) webWords() webText {
	if w, ok := webWords[s.lang().Code]; ok {
		return w
	}
	return webWords["en"]
}

// isWebPage is whether a path is one of the web's own pages. A folder web/ the owner made before is not theirs to lose:
// its pages do not end in .web.
func isWebPage(path string) bool { return memory.FromTheWeb(path) }

// webSide is the web's page that goes with a page: itself when it is one, the first when a subject has several.
func webSide(path string) string {
	p := strings.TrimSuffix(path, ".md")
	if isWebPage(path) {
		return webMoreRe.ReplaceAllString(p, webSuffix) + ".md"
	}
	return webArea + "/" + p + webSuffix + ".md"
}

// webMore is the nth page of a subject, from its first: web/bob.web.md, web/bob.web-2.md.
func webMore(first string, n int) string {
	if n < 2 {
		return first
	}
	return strings.TrimSuffix(first, ".md") + "-" + strconv.Itoa(n) + ".md"
}

// openRooms are the pages of people the owner opened to the web: what the page who-is-speaking lists in its front matter
// (`web: [people/bob]`: people/bob.md and all under people/bob/), while the feature `people` is on. There a web chat
// writes as a client at home does, but for deleting and moving. Only a person's own pages open, never the area whole or
// another one, whatever the line says; and only a client at home writes that line.
func (s *Server) openRooms(ctx context.Context) ([]string, error) {
	if !s.enabled(ctx).Has("people") {
		return nil, nil
	}
	d, err := s.cfg.Memory.Get(ctx, memory.PeoplePage(s.areas)+".md")
	if err != nil || d == nil {
		return nil, err
	}
	var out []string
	for _, r := range frontmatter.List(d.Body, "web") {
		r = strings.TrimSuffix(slugPath(r), ".md")
		parts := strings.Split(r, "/")
		if len(parts) < 2 || parts[0] != s.areas.People || slices.Contains(parts, "..") || slices.Contains(parts, ".") {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func inRoom(path string, rooms []string) bool {
	return slices.ContainsFunc(rooms, func(r string) bool { return path == r+".md" || strings.HasPrefix(path, r+"/") })
}

// webWithinCap refuses once a cloud client has made webWriteCap changes in the last 24 hours, counted in the revisions
// it left, as the upkeep's.
func (s *Server) webWithinCap(ctx context.Context) error {
	n, err := s.cfg.Memory.RevisionsBy(ctx, s.by(ctx), time.Now().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	if n >= webWriteCap {
		return refusal("(call)", fmt.Sprintf("the web made its %d changes for these 24 hours", webWriteCap), "tell the person; it goes on tomorrow, or from a client at home")
	}
	return nil
}

// nameTaken is the page outside the rooms that a new page in one would take a name from, "" when there is none: a [[link]]
// and a fact told at home go by file name, and the page nearest the root wins.
func (s *Server) nameTaken(ctx context.Context, path string, rooms []string) (string, error) {
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return "", err
	}
	if p := resolve(strings.TrimSuffix(path1(path), ".md")); p != "" && !inRoom(p, rooms) {
		return p, nil
	}
	return "", nil
}

// webJudge is what an edit, a write or a restore of a cloud client must keep. The page is judged under every reading of
// its path the executor could take (as written, as a slug, as the page found), and all must be the web's or opened to it.
func (s *Server) webJudge(ctx context.Context, a protocol.MemoryWrite) error {
	rooms, err := s.openRooms(ctx)
	if err != nil {
		return err
	}
	closed := refusal("path", a.Op+" on "+a.Path+" is not for a cloud client: a web chat does not change the owner's pages",
		"keep what was said with op remember and about the same page: it goes on a page beside it, which every chat finds")
	written, err := memory.CleanPath(a.Path)
	if err != nil {
		return closed
	}
	read, err := s.pagePath(ctx, a.Path)
	if err != nil {
		return err
	}
	// the page the op will change: a write goes by the slug, a restore by the path as written
	var cur *memory.Doc
	switch a.Op {
	case "write":
		cur, err = s.cfg.Memory.Get(ctx, read)
	case "restore":
		cur, err = s.cfg.Memory.Get(ctx, written)
	default:
		cur, err = s.getPage(ctx, a.Path)
	}
	if err != nil {
		return closed
	}
	paths := []string{written, read}
	if cur != nil {
		paths = append(paths, cur.Path)
	}
	own := true
	for _, p := range paths {
		if room := inRoom(p, rooms); !room && !isWebPage(p) {
			return closed
		} else if room {
			own = false
		}
	}
	next := a.Body
	switch a.Op {
	case "write":
		// without the version it replaces, a line written at home a moment ago would go with the rest
		if cur != nil && a.BaseRev == nil {
			return refusal("base_rev", "missing", "read the page with memory_read and pass its rev")
		}
	case "edit":
		if cur == nil {
			return nil // the executor says it is not there
		}
		next = strings.Replace(cur.Body, a.Find, a.Replace, 1)
	case "restore":
		if err := s.webRestorable(ctx, written, a.Rev); err != nil {
			return err
		}
		old, err := s.cfg.Memory.Revision(ctx, written, a.Rev)
		if err != nil || old == nil {
			return err
		}
		next = old.Body
	}
	if !own && cur == nil {
		if other, err := s.nameTaken(ctx, read, rooms); err != nil {
			return err
		} else if other != "" {
			return refusal("path", other+" already answers to «"+nameOf(read)+"»", "give the page a name of its own")
		}
	}
	if own && cur == nil {
		return refusal("op", "a page of the web is begun with a fact", "use op remember with about; then op write on the path it answers replaces the page")
	}
	if !own {
		var names []string
		if cur == nil {
			names = append(names, nameOf(read))
		}
		if t := memory.TitleOf(read, next); cur == nil || t != memory.TitleOf(cur.Path, cur.Body) {
			names = append(names, t)
		}
		for _, n := range names {
			if taken, err := s.ownersName(ctx, n, rooms); err != nil {
				return err
			} else if taken {
				return refusal("body", "«"+n+"» is already the name of something of the owner's", "give the page a name and a title of its own")
			}
		}
	}
	return s.webKeeps(ctx, cur, next, own, rooms)
}

// ownersName is whether a title or a file name at home stands for something of the owner's: links, facts and readings go by title too.
// It asks as each of them reads a name: as a link, as the path of a page, and folded to words, where «Two Moons.» is
// «two moons» and «me» is the owner.
func (s *Server) ownersName(ctx context.Context, title string, rooms []string) (bool, error) {
	all, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return false, err
	}
	theirs := slices.DeleteFunc(placeable(all), func(p memory.Info) bool { return inRoom(p.Path, rooms) })
	if owner, _, err := s.aboutOwner(ctx, title, theirs); err != nil {
		return false, err
	} else if owner {
		return true, nil
	}
	// a project with a card and no page, or known only by its folder, still has a name facts go by
	projects, err := s.knownProjects(ctx)
	if err != nil {
		return false, err
	}
	for k := range projects {
		if words(k) == words(title) || words(path1(k)) == words(title) {
			return true, nil
		}
	}
	for _, p := range theirs {
		if slices.ContainsFunc(append([]string{p.Title, nameOf(p.Path)}, p.Aka...), func(n string) bool { return words(n) == words(title) }) {
			return true, nil
		}
	}
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return false, err
	}
	path, err := s.pagePath(ctx, title)
	if err != nil {
		return true, nil // what is no name of a page is none a page needs
	}
	for _, name := range []string{title, strings.TrimSuffix(path, ".md")} {
		if p := resolve(name); p != "" && !inRoom(p, rooms) {
			return true, nil
		}
	}
	return false, nil
}

// cloudAuthor is whether a version or a line is a cloud client's, by the mark the server puts on its author.
func cloudAuthor(by string) bool { return strings.HasSuffix(by, " [cloud]") }

// webRestorable refuses a version older than the last change or removal made at home: what the owner took out stays out.
func (s *Server) webRestorable(ctx context.Context, path string, rev int) error {
	history, err := s.cfg.Memory.History(ctx, path)
	if err != nil {
		return err
	}
	for _, v := range history {
		if v.Rev > rev && !cloudAuthor(v.By) {
			return refusal("rev", "the page was changed or removed at home after that version",
				"leave what was done at home; say what to add with op remember or edit")
		}
	}
	return nil
}

// webKeeps is what a page the web changes keeps: its front matter, no link out of the web's pages, no hidden text; and,
// on the web's own pages, the title the server gave and every line a client at home wrote.
func (s *Server) webKeeps(ctx context.Context, cur *memory.Doc, next string, own bool, rooms []string) error {
	was := bodyOf(cur)
	if !frontKept(was, next, own) {
		return refusal("body", "a web chat does not change a page's front matter", "give it back as memory_read has it, or change the text with op edit")
	}
	if strings.Count(next, "<!--") > strings.Count(was, "<!--") {
		return refusal("body", "hidden text (an HTML comment)", "write it in the open, or leave it out")
	}
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return err
	}
	for _, m := range linkRe.FindAllString(next, -1) {
		if strings.Contains(was, m) {
			continue
		}
		target, _, _ := strings.Cut(strings.Trim(m, "[]"), "|")
		target, _, _ = strings.Cut(target, "#")
		if p := resolve(strings.TrimSpace(target)); p == "" || !isWebPage(p) && !inRoom(p, rooms) {
			return refusal("body", "a web chat does not link to the owner's pages: "+m, "name the page in plain words, with no [[ ]]")
		}
	}
	if !own || cur == nil {
		return nil
	}
	if t := memory.TitleOf(cur.Path, was); t != memory.TitleOf(cur.Path, next) || titleOf(cur.Path, was) != titleOf(cur.Path, next) {
		return refusal("body", "the title of a page of the web is the server's", "keep it as it is: «"+t+"»")
	}
	lines, err := s.cfg.Memory.LineAuthors(ctx, cur.Path)
	if err != nil {
		return err
	}
	for _, l := range lines.Lines {
		// a line older than the versions compared may be the owner's: it stays too
		if home := l.Unknown || memory.OwnerAuthor(l.By, s.cfg.By); home && strings.TrimSpace(l.Text) != "" && !slices.Contains(strings.Split(next, "\n"), l.Text) {
			return refusal("body", "a line written at home would go: «"+firstWords(l.Text)+"»", "leave that line as it is")
		}
	}
	return nil
}

// frontKept is whether a page's front matter stays as it is written, line by line: read as fields, a second `aka` or a
// line added to a list would not show. Where it only says the kind, which the memory writes itself, it may be left out.
func frontKept(was, next string, own bool) bool {
	old, _, had := frontmatter.Split(was)
	now, _, has := frontmatter.Split(next)
	if !has {
		return !own && onlyKind(old)
	}
	return had && strings.TrimSpace(now) == strings.TrimSpace(old)
}

func onlyKind(front string) bool {
	for _, l := range strings.Split(front, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "kind:") && !strings.HasPrefix(l, "is:") {
			return false
		}
	}
	return true
}

// webRemember keeps what a web chat was told, at once: on the page `about` names when the owner opened it to the web,
// else on the web's own page beside it (or beside the page the text names or is near, or the web's page of notes).
func (s *Server) webRemember(ctx context.Context, one, about string, now time.Time) (*remembered, []string, error) {
	one = strings.TrimSpace(spaceRe.ReplaceAllString(plainText(one), " "))
	if one == "" {
		return nil, []string{"nothing to remember"}, nil
	}
	rooms, err := s.openRooms(ctx)
	if err != nil {
		return nil, nil, err
	}
	if r := []rune(strings.TrimSpace(about)); len(r) > webTitle {
		about = string(r[:webTitle]) // a name, not a text: the page's file is called so
	}
	w := s.webWords()
	mark := w.from
	if person := personOf(s.by(ctx)); person != "" {
		mark += ", " + person
		// «me» said in another person's app is them, not the owner
		if slices.Contains(selfWords, words(about)) {
			about = s.areas.People + "/" + person
		}
	}
	line := "- " + one + " (" + mark + ", " + tasks.DayOf(now, s.zone) + ")"
	for try := 1; ; try++ {
		r, errs, err := s.webPlace(ctx, one, about, line, w, rooms)
		if !errors.Is(err, memory.ErrChanged) || try == appendTries {
			return r, errs, err
		}
	}
}

// webPlace is one try of webRemember, on the pages as they are now.
func (s *Server) webPlace(ctx context.Context, one, about, line string, w webText, rooms []string) (*remembered, []string, error) {
	all, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return nil, nil, err
	}
	live := map[string]memory.Info{}
	for _, p := range all {
		live[p.Path] = p
	}
	home := placeable(all)
	var on target
	if about = strings.TrimSpace(about); about != "" {
		if on, err = s.aboutTarget(ctx, about, home); err != nil {
			return nil, nil, err
		}
		if on.no != "" {
			return nil, []string{on.no}, nil
		}
		// the page as a recall showed it, by its title
		for _, p := range all {
			if isWebPage(p.Path) && words(p.Title) == words(about) {
				on.page = p.Path
			}
		}
	} else if on.page, _, _, err = s.placeByText(ctx, one, home); err != nil {
		return nil, nil, err
	} else if on.page == "" {
		on.path, on.title = s.areas.Notes+".md", s.areas.Notes
	}
	if at := cmp.Or(on.page, on.path); inRoom(at, rooms) {
		r, err := s.webInRoom(ctx, at, on, line, rooms)
		if err != nil || r != nil {
			return r, nil, err
		}
	}
	title := on.title
	if rest, ok := strings.CutPrefix(title, s.areas.People+"/"); ok {
		title = rest // a person is named, not filed
	}
	if p, ok := live[on.page]; ok {
		title, _, _ = strings.Cut(p.Title, " ("+w.from)
	}
	first := webSide(cmp.Or(on.page, on.path))
	if _, ok := live[first]; !ok && on.page != "" {
		// the web began the page before the owner had one of that name
		if early := webArea + "/" + strings.TrimSuffix(path1(on.page), ".md") + webSuffix + ".md"; live[early].Path != "" {
			first = early
		}
	}
	n := 1
	for live[webMore(first, n+1)].Path != "" {
		n++
	}
	head := "## " + s.lang().NotesHead
	if cur, err := s.cfg.Memory.Get(ctx, webMore(first, n)); err != nil {
		return nil, nil, err
	} else if cur != nil {
		next := addNote(cur.Body, line, head)
		// a page is as long as a recall shows whole
		if utf8.RuneCountInString(withoutFront(next)) <= recallPageChars {
			return s.webPut(ctx, cur.Path, next, line, cur)
		}
		n++
	}
	body := "---\nkind: " + string(memory.KindSource) + "\nis: web\norigin: " + w.origin + "\n---\n# " + webTitled(title, w.from, n) + "\n\n" + w.lede
	if on.page != "" && !isWebPage(on.page) {
		body += " " + strings.Replace(w.beside, "{page}", "[["+strings.TrimSuffix(on.page, ".md")+"]]", 1)
	}
	return s.webPut(ctx, webMore(first, n), body+"\n\n"+head+"\n\n"+line+"\n", line, nil)
}

// webPut writes a page of the web by the memory's rules (no secret, no word the owner blocks); cur is nil for a new one.
func (s *Server) webPut(ctx context.Context, path, body, line string, cur *memory.Doc) (*remembered, []string, error) {
	v, err := s.check(ctx, path, body, bodyOf(cur), cur == nil, true)
	if err != nil {
		return nil, nil, err
	}
	if len(v.errors) > 0 {
		return nil, v.errors, nil
	}
	rev := 0
	if cur != nil {
		rev = cur.Rev
	}
	d, err := s.cfg.Memory.WriteAt(ctx, path, body, s.by(ctx), rev)
	if err != nil {
		return nil, nil, err
	}
	return &remembered{Remembered: d.Path, How: "web", Line: line,
		Reason: s.webKept(ctx), rev: d.Rev}, nil, nil
}

// webKept is what a web chat is told of a fact it kept, and whose app it is when the owner connected it for another
// person: without it an assistant wonders why «me» went to Marta's page.
func (s *Server) webKept(ctx context.Context) string {
	kept := "kept: every new chat finds it. To correct it, op edit on this page"
	if person := personOf(s.by(ctx)); person != "" {
		kept += ". This app is " + person + "'s: «me» here is " + person
	}
	return kept
}

// webInRoom puts the line on a page the owner opened to the web, or makes the page; nil when it would not do (the page is
// full, the name is another page's): the line then goes beside it like any other.
func (s *Server) webInRoom(ctx context.Context, path string, on target, line string, rooms []string) (*remembered, error) {
	cur, err := s.cfg.Memory.Get(ctx, path)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		if other, err := s.nameTaken(ctx, path, rooms); err != nil || other != "" {
			return nil, err
		}
		for _, n := range []string{nameOf(path), on.title} {
			if taken, err := s.ownersName(ctx, n, rooms); err != nil || taken {
				return nil, err
			}
		}
	}
	next, how, rev := "# "+capital(on.title)+"\n\n"+strings.TrimPrefix(line, "- ")+"\n", "new", 0
	if cur != nil {
		next, how, rev = addNote(cur.Body, line, "## "+s.lang().NotesHead), "about", cur.Rev
	}
	// a line put here is held to what a write is; one that would not pass goes beside
	if err := s.webKeeps(ctx, cur, next, false, rooms); err != nil {
		var refused *callError
		if errors.As(err, &refused) {
			return nil, nil
		}
		return nil, err
	}
	v, err := s.check(ctx, path, next, bodyOf(cur), cur == nil, true)
	if err != nil || len(v.errors) > 0 {
		return nil, err
	}
	d, err := s.cfg.Memory.WriteAt(ctx, path, next, s.by(ctx), rev)
	if err != nil {
		return nil, err
	}
	return &remembered{Remembered: d.Path, How: how, Line: line, rev: d.Rev}, nil
}

// personOf is whose app a web chat is, when the owner connected it for somebody else: `kedalio-core pair -for Marta` names
// the client «Claude · Marta» (identity.namedFor). "" for the owner's own. It gives no right: an app that took such a
// name would only put its own words on that person's page of the web.
func personOf(by string) string {
	i := strings.LastIndex(by, " [") // the mark: [cloud], or the scope it was narrowed to
	if i < 0 || !strings.HasPrefix(by, "oauth:") || !strings.HasSuffix(by, "]") {
		return ""
	}
	name := by[:i]
	_, person, _ := strings.Cut(name, " · ")
	return strings.TrimSpace(person)
}

// plainText is a text with no link and no hidden text left in it: taking a mark away can make another («<!<!----»), so
// it goes on until there is none.
func plainText(t string) string {
	t = plainLinks(t)
	for next := marks.Replace(t); next != t; next = marks.Replace(t) {
		t = next
	}
	return t
}

// webTitled is the title of a page of the web: the subject's, on one short plain line, and where it came from.
func webTitled(title, from string, n int) string {
	t := strings.Join(strings.Fields(unmarked.Replace(title)), " ")
	if r := []rune(t); len(r) > webTitle {
		t = strings.TrimSpace(string(r[:webTitle]))
	}
	if n > 1 {
		from += ", " + strconv.Itoa(n)
	}
	return capital(cmp.Or(t, "?")) + " (" + from + ")"
}

// capital is the text with its first letter in upper case.
func capital(t string) string {
	r, n := utf8.DecodeRuneInString(t)
	if n == 0 {
		return t
	}
	return string(unicode.ToUpper(r)) + t[n:]
}

// path1 is the last part of a path.
func path1(p string) string { return p[strings.LastIndex(p, "/")+1:] }

// webKeptFrom refuses the upkeep any call that names a page of the web, to read it, write it or throw it away: it is a
// model nobody watches, and what a stranger's page got written there must not pass through it into the owner's. A name is
// judged as spelled and as the page it resolves to.
func (s *Server) webKeptFrom(ctx context.Context, raw []byte) []issue {
	var a struct{ Path, From, To, About, Folder string }
	if json.Unmarshal(raw, &a) != nil {
		return nil // the executor's to refuse
	}
	names := []string{a.Folder + "/x" + webSuffix}
	resolve, err := s.cfg.Memory.Resolver(ctx)
	if err != nil {
		return []issue{{"(call)", "the pages could not be read", "try again"}}
	}
	for _, p := range []string{a.Path, a.From, a.To, a.About} {
		if p == "" {
			continue
		}
		names = append(names, p, slugPath(p), resolve(strings.TrimSuffix(slugPath(p), ".md")))
		// a name that is no path is the executor's to refuse
		if d, err := s.find(ctx, p); err == nil && d != nil {
			names = append(names, d.Path)
		}
	}
	if slices.ContainsFunc(names, func(p string) bool { return isWebPage(p) || isWebPage(slugPath(p)) }) {
		return []issue{{"path", "the web's own pages are not for the upkeep", "leave them to the owner; they are not part of a nightly job"}}
	}
	return nil
}
