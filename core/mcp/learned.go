package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"kedalio/core/clip"
	"kedalio/core/memory"
	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/protocol"
)

// maxSkillsShown is how many skills a session start lists for a project: title and one line each.
const maxSkillsShown = 8

// learnedForSession adds what the memory has learned about the owner to a session start: their rules on what not to
// keep (`keep`), their short profile (`profile`) and the skills linked to the project (`skills`). What is not there is
// left out, so a memory that has none of it answers as before.
func (s *Server) learnedForSession(ctx context.Context, project string, out map[string]any) error {
	if k, err := s.keepForSession(ctx); err != nil {
		return err
	} else if k != nil {
		out["keep"] = k
	}
	if p, err := s.profileForSession(ctx); err != nil {
		return err
	} else if p != nil {
		out["profile"] = p
	}
	if err := s.knownForSession(ctx, project, out); err != nil {
		return err
	}
	if project == "" { // a project has its card and its page
		pages, err := s.pagesForSession(ctx, out)
		if err != nil {
			return err
		}
		if len(pages) > 0 {
			out["pages"] = pages
		}
	}
	all, err := s.cfg.Memory.List(ctx, s.areas.Skills+"/", memoryListAll)
	if err != nil || len(all) == 0 {
		return err
	}
	skills := map[string]any{"count": len(all)}
	if project != "" {
		linked, err := s.skillsLinkedTo(ctx, project)
		if err != nil {
			return err
		}
		if len(linked) > 0 {
			skills["linked"] = linked
		}
	}
	out["skills"] = skills
	return nil
}

// maxPagesListed is up to how many pages a session start with no project says what the memory holds, a line each, of at most
// pageLine characters after the path. SessionText gives the list up for one line when it does not fit (maxSessionText).
const maxPagesListed, pageLine = 40, 90

// pagesForSession is what a small memory holds, one line a page: its path and the sentence under its title. A request
// often does not name what it depends on («what do I cook for the children?» and an allergy), so nobody searches for it;
// an assistant that has read the list does. A larger memory is not listed: it is searched. A page the web wrote on is not
// among them, name included: a session reads no word of the web by itself. Nor is one that is already in out.
func (s *Server) pagesForSession(ctx context.Context, out map[string]any) ([]string, error) {
	all, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return nil, err
	}
	people := s.enabled(ctx).Has("people")
	said := []string{s.profilePath(), s.keepPath(), memory.PeoplePage(s.areas) + ".md"}
	for _, key := range []string{"owner", "facts"} {
		if m, ok := out[key].(map[string]any); ok {
			said = append(said, m["page"].(string))
		}
	}
	var paths []string
	for _, p := range all {
		area := areaOf(p.Path)
		if s.isLog(area) || area == "views" || area == s.areas.Skills || isTask(p.Path) || isWebPage(p.Path) ||
			strings.HasSuffix(p.Path, "/card.md") || slices.Contains(said, p.Path) || area == s.areas.Self && people {
			continue // with `people` on, whoever speaks may not be the owner
		}
		if paths = append(paths, p.Path); len(paths) > maxPagesListed {
			return nil, nil
		}
	}
	var lines []string
	for _, p := range paths {
		by, err := s.cfg.Memory.WrittenBy(ctx, p)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(by, func(by string) bool { return !memory.OwnerAuthor(by, s.cfg.By) && by != upkeepAuthor }) {
			continue
		}
		d, err := s.cfg.Memory.Get(ctx, p)
		if err != nil {
			return nil, err
		}
		if d != nil {
			lines = append(lines, strings.TrimSuffix(d.Path, ".md")+": "+clip.Words(ledeOf(d.Body), pageLine))
		}
	}
	return lines, nil
}

// skillsLinkedTo are the skills the project's card links to or that link to it, at most maxSkillsShown, each as its
// path, title and the sentence under the title.
func (s *Server) skillsLinkedTo(ctx context.Context, project string) ([]map[string]string, error) {
	card, err := s.cardPath(ctx, project)
	if err != nil {
		return nil, err
	}
	links, err := s.cfg.Memory.Links(ctx, card, nil)
	if err != nil {
		return nil, err
	}
	var paths []string
	seen := map[string]bool{}
	add := func(p string) {
		if strings.HasPrefix(p, s.areas.Skills+"/") && !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for _, l := range links.Out {
		add(l.Path)
	}
	for _, b := range links.Back {
		add(b)
	}
	var out []map[string]string
	for _, p := range paths {
		if len(out) == maxSkillsShown {
			break
		}
		d, err := s.cfg.Memory.Get(ctx, p)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		out = append(out, map[string]string{"path": d.Path, "title": d.Title, "line": ledeOf(d.Body)})
	}
	return out, nil
}

// ledeOf is the first plain line under a page's title, cut to a short line.
func ledeOf(body string) string {
	lines := strings.Split(strings.TrimSpace(withoutFront(body)), "\n")
	for _, l := range lines[1:] {
		if l = strings.TrimSpace(l); l != "" && !notPlain.MatchString(l) {
			if r := []rune(l); len(r) > 160 {
				return string(r[:160]) + "…"
			}
			return l
		}
	}
	return ""
}

// knownWords is the most words of a project's page that cannot come whole.
const knownWords = 300

// maxSessionText is the most characters of SessionText. Of a hook that says more than 10,000 Claude Code shows the first 2,000
// and leaves the rest in a file, and the hook has words of its own to add.
const maxSessionText = 8800

// knownForSession adds what holds before anything is asked: the owner's own page (how to answer them, what they never
// want) and the project's. An assistant looks in the memory when a request sounds as if something were missing; «suggest
// some names» does not, and the preference it breaks was one call away. The profile, when there is one, comes first and
// the owner's page still comes, since `remember` writes there.
func (s *Server) knownForSession(ctx context.Context, project string, out map[string]any) error {
	pages, err := s.cfg.Memory.LivePages(ctx)
	if err != nil {
		return err
	}
	add := func(key, path, note string, cut func(string, int) string) error {
		if path == "" {
			return nil
		}
		d, err := s.cfg.Memory.Get(ctx, path)
		if err != nil || d == nil {
			return err
		}
		text, err := s.withoutOthers(ctx, d.Path, strings.TrimSpace(withoutFront(d.Body)))
		if err != nil || text == "" {
			return err
		}
		n := knownWords
		if key == "owner" { // a page as long as the rules let one be comes whole
			n = hardWords * 11 / 10
		}
		out[key] = map[string]any{"page": d.Path, "text": cut(text, n), "note": note}
		return nil
	}
	// with `people` on, whoever speaks may not be the owner: their page would pass for the speaker's
	if own := s.ownerPage(pages); own != s.profilePath() && !s.enabled(ctx).Has("people") {
		if err := add("owner", own, "What the owner said of themself and of how to work for them: it holds for this request too, even when nothing in it says so.", asksFirst); err != nil {
			return err
		}
	}
	name := project
	if f, ok := out["folder"].(map[string]any); ok && name == "" {
		// a folder no project has: the page of its name, if the memory has one
		if ask, ok := f["ask"].(map[string]any); ok {
			if prop, ok := ask["proposal"].(*projects.Proposal); ok && prop != nil {
				name = prop.Path
			}
		}
	}
	if name == "" {
		return nil
	}
	about := ""
	for _, p := range []string{s.areas.Projects + "/" + name + ".md", path.Base(name) + ".md"} {
		if about == "" && slices.ContainsFunc(pages, func(i memory.Info) bool { return i.Path == p }) {
			about = p
		}
	}
	return add("facts", about, "What the memory holds on this project; memory_recall for the rest.", wholePage)
}

// asks are words of a line that tells an assistant how to work («never more than three options», «sempre in italiano»), in
// the languages a memory can have. The core has no model: a line it takes for a request by mistake costs a few words.
var asks = regexp.MustCompile(`(?i)(^|[^\p{L}])(never|always|prefer\p{L}*|don[’\']t|do not|at most|no more than|avoid|only when|` +
	`mai|sempre|preferi\p{L}*|al massimo|evita\p{L}*|non (?:mi|voglio|scrivere|usare|fare)|solo se|` +
	`nunca|siempre|prefiero|evitar?|no (?:quiero|me)|jamais|toujours|préfère|évite[rz]?|ne (?:pas|me)|` +
	`nie|niemals|immer|bevorzug\p{L}*|vermeide\p{L}*|höchstens|prefiro|não (?:quero|me))([^\p{L}]|$)`)

// asksFirst is a page in full when it has at most n words; a longer one is its opening and the lines that ask for
// something, the newest first, up to n words. So a preference said last year is not cut off by everything said since,
// and what else the page holds stays out of conversations it has no part in.
func asksFirst(text string, n int) string {
	if len(nonSpace.FindAllStringIndex(text, -1)) <= n {
		return text
	}
	lines := strings.Split(text, "\n")
	var head, kept []string
	for i, l := range lines {
		if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "## ") {
			lines = lines[i:]
			break
		}
		head = append(head, l)
	}
	left := n - len(strings.Fields(strings.Join(head, " ")))
	for _, l := range slices.Backward(lines) {
		if w := len(strings.Fields(l)); asks.MatchString(l) && w <= left {
			kept = append(kept, l)
			left -= w
		}
	}
	return cutWords(strings.TrimSpace(strings.Join(head, "\n")), n) + "\n\n" + strings.Join(kept, "\n") + "\n[…] the rest is on the page"
}

// wholePage is a page as long as the rules let one be (hardWords, and the tenth they forgive), and of a longer one what
// bothEnds keeps. A project's page comes whole because of what each cut did, asked twelve things by a real Claude: cut
// from its start it kept the facts that had been replaced and not the ones that replaced them (`remember` adds at the
// end), cut from its end it lost old ones that still hold, cut in the middle what is there. Whole, no answer was wrong and nothing had to be read again.
func wholePage(text string, n int) string {
	if len(nonSpace.FindAllStringIndex(text, -1)) <= hardWords*11/10 {
		return text
	}
	return bothEnds(text, n)
}

// bothEnds is a page in full when it has at most n words; a longer one is its first lines and its last ones, half of the words
// each, and says what is missing between them. `remember` adds at the end: cut from the start, a page kept a fact that had been
// replaced and dropped the one that replaced it; cut from the end, it lost what was said first and still holds.
func bothEnds(text string, n int) string {
	if len(nonSpace.FindAllStringIndex(text, -1)) <= n {
		return text
	}
	lines := strings.Split(text, "\n")
	top, words := 0, 0
	for top < len(lines) && words+len(strings.Fields(lines[top])) <= n/2 {
		words += len(strings.Fields(lines[top]))
		top++
	}
	if top == 0 {
		return cutWords(text, n)
	}
	end, words := len(lines), 0
	for end > top && words+len(strings.Fields(lines[end-1])) <= n/2 {
		end--
		words += len(strings.Fields(lines[end]))
	}
	return strings.Join(lines[:top], "\n") + "\n[…] lines are missing here, newer than those above: read the page before you answer on something it may say\n" +
		strings.Join(lines[end:], "\n")
}

// SessionText is what a session start holds for a folder as plain text, for a client that can put it before the first word
// of a conversation (a Claude Code SessionStart hook). Text and not the tool's JSON, and only what bears on work: the same
// facts wrapped in the whole answer made Claude miss a plain question that had nothing to do with them, 13 times of 15.
func (s *Server) SessionText(ctx context.Context, dir string) (string, error) {
	start, err := s.sessionStart(ctx, protocol.SessionStart{Dir: dir})
	if err != nil {
		return "", err
	}
	project, _ := start["project"].(string)
	card := ""
	if project != "" {
		if card, err = s.cardPath(ctx, project); err != nil {
			return "", err
		}
	}
	var parts []string
	// what a part becomes when all of them are too long together, the first to give way first
	type short struct {
		part int
		text string
	}
	var shorter []short
	var owner *short // gives way after every other one
	page := func(key, field, head string) {
		m, _ := start[key].(map[string]any)
		text, _ := m[field].(string)
		from, _ := m["page"].(string)
		if text == "" {
			return
		}
		if key == "card" {
			from = card
		}
		// a page nobody can say who wrote is left to be asked for; a hint is the core's own words
		if from == "" {
			if text = strings.TrimSpace(text); text != "" {
				parts = append(parts, head+"\n"+text)
			}
			return
		}
		if text, err = s.withoutOthers(ctx, from, text); err != nil {
			slog.Warn("who wrote a page of the session start could not be read", "err", err)
			text = ""
		}
		if text = strings.TrimSpace(text); text != "" {
			if key == "owner" {
				owner = &short{len(parts), head + "\n" + asksFirst(text, knownWords)}
			}
			if key == "facts" {
				shorter = append(shorter, short{len(parts), head + "\n" + bothEnds(text, knownWords)})
			}
			parts = append(parts, head+"\n"+text)
		}
	}
	// all that session_start would have told, since whoever reads this is told not to call it
	page("people", "text", "Who uses this account, one of whom is speaking:")
	page("people", "hint", "Who uses this account:")
	page("keep", "rules", "What they never want kept, by its meaning:")
	if k, _ := start["keep"].(map[string]any); k != nil {
		if words, _ := k["blocked"].([]string); len(words) > 0 {
			parts = append(parts, "Words the memory refuses: "+strings.Join(words, ", "))
		}
	}
	page("profile", "text", "How they want to be helped:")
	page("owner", "text", "About them:")
	page("facts", "text", "About this project:")
	page("card", "text", "Where this project stands:")
	if l, _ := start["pages"].([]string); len(l) > 0 {
		shorter = append(shorter, short{len(parts), fmt.Sprintf("The memory has %d other pages: memory_recall finds what they say.", len(l))})
		parts = append(parts, "The other pages of the memory, by their first line; memory_read has the rest:\n- "+strings.Join(l, "\n- "))
	}
	list := func(key, head string) {
		if l, _ := start[key].([]string); len(l) > 0 {
			parts = append(parts, head+"\n- "+strings.Join(l, "\n- "))
		}
	}
	if own, _ := start["own"].(map[string]any); own != nil { // open leaves out what these say
		for _, x := range [][2]string{{"overdue", "Overdue here:"}, {"today", "Due here today:"}} {
			if l, _ := own[x[0]].([]string); len(l) > 0 {
				parts = append(parts, x[1]+"\n- "+strings.Join(l, "\n- "))
			}
		}
	}
	if project != "" {
		list("open", "Open tasks of this project:")
	} else {
		list("open", "Open tasks of no project:")
	}
	list("urgent", "Urgent elsewhere:")
	if n, _ := start["to_confirm"].(int); n > 0 {
		parts = append(parts, fmt.Sprintf("Tasks made from the web that wait for their yes: %d. Say it once, act on none.", n))
	}
	if box, _ := start["inbox"].(map[string]any); box != nil {
		if n, _ := box["count"].(int); n > 0 {
			parts = append(parts, fmt.Sprintf("Notes in the inbox, still to be sorted: %d.", n))
		}
	}
	if _, asks := start["folder"].(map[string]any); asks {
		parts = append(parts, "This folder is of no project yet. When work begins here, call session_start with its path: it says what to ask.")
	}
	if owner != nil {
		shorter = append(shorter, *owner)
	}
	text := strings.Join(parts, "\n\n")
	for _, x := range shorter {
		if utf8.RuneCountInString(text) <= maxSessionText {
			break
		}
		parts[x.part] = x.text
		text = strings.Join(parts, "\n\n")
	}
	return tasks.ShowMarks(text), nil
}
