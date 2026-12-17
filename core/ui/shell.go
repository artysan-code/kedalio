package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The app's shell: the first screen is a question field with the Map of the memory behind it (docs/ui.md). Everything the
// owner reads is drawn here as text and real links; the script only moves things (chat, Map, preview) and never has its own
// words. Without the Map (an old server, no WebGL2, no access) the same pages are a list.

const (
	// fewPages is how many pages still count as «a few»: the Map says so instead of looking sparse by accident.
	fewPages = 30
	// listPerArea is how many pages of an area the list shows; the Pages screen has them all.
	listPerArea = 40
	// shellRecent is how many recent pages stand in for the Map's list when the Map cannot be read.
	shellRecent = 50
)

// graphWait is how long the first screen waits for the graph; a variable so a test need not wait.
var graphWait = 3 * time.Second

// Map states of the shell, the words of docs/ui-states.md for the part behind the question.
const (
	mapReady     = "ready"
	mapNone      = "empty"
	mapTooOld    = "too-old"
	mapNeedsFull = "needs-full"
	mapSlow      = "slow"
	mapFailed    = "error"
)

// shellView is what the first screen and the full-screen Map draw around the canvas.
type shellView struct {
	On   bool   // the shell is drawn (the connection is up and the memory could be read)
	Mode string // "chat" or "map": where the app starts
	// Map is the state of the part behind the question; MapNote says what it needs when it is not ready.
	Map, MapNote string
	Pages, Links int
	Few, NoLinks bool
	Key          string // a fingerprint of the graph: the engine keeps the positions under it
	Areas        []mapArea
	More         int // pages the list does not show
	DueChip      bool
	UnChip       bool
	// AIModel is the model that answers the chat, when the owner turned it on for this memory; empty: the plain chat.
	AIModel string
	AIChip  string // the words of the chip that leads to the settings
}

type mapLink struct{ Href, Title string }

// mapArea is a folder of the memory with its count and its best-linked pages, for the list equivalent.
type mapArea struct {
	Key, Label string
	N          int
	Top        []mapLink
}

type mapWord struct{ K, V string }

// mapAreaOf is the first folder of a path: the area a page belongs to ("" for a page at the top).
func mapAreaOf(path string) string {
	if i := strings.Index(path, "/"); i > 0 {
		return path[:i]
	}
	return ""
}

func (s *Server) areaLabel(l *loc, key string) string {
	if key == "" {
		return l.T("map.area.root")
	}
	return prettyPath(key + ".md")
}

// shellFill is the first screen (mode "chat") and the Map on the whole screen (mode "map"). Each part reads on its own: a
// part that cannot be had says so and the others still work.
func (s *Server) shellFill(mode string) func(context.Context, *Reader, *http.Request, *view) error {
	return func(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
		var recent []Found
		if mode == "chat" {
			if err := s.home(ctx, rd, r, v); err != nil {
				return err
			}
			recent = v.Home.Recent
		} else {
			f, err := rd.Recent(ctx, "", shellRecent)
			if err != nil {
				return err
			}
			recent = f
			if len(f) == 0 {
				v.Status, v.Message = stEmpty, v.L.T("state.home.empty")
			}
		}
		sh := &v.Shell
		sh.Mode = mode
		sh.DueChip = mode == "chat" && v.Home.ShowDue && v.Home.DueStatus == "" && v.Home.Due != nil
		if st := s.aiState(v.L); st["ready"] == true {
			sh.AIModel, _ = st["model"].(string)
		}
		sh.UnChip = mode == "chat" && v.Home.ShowUnanswered && v.Home.UnStatus == ""

		// the Map is not worth a wait: a core that is slow to answer the graph still lets the question in at once
		// (the script asks again and the screen is made anew when the answer is there)
		gctx, stop := context.WithTimeout(ctx, graphWait)
		g, err := s.graph(gctx, rd, "")
		stop()
		switch {
		case err == nil && len(g.Nodes) > 0:
			sh.Map = mapReady
			sh.Pages, sh.Links = len(g.Nodes), len(g.Links)
			sh.Few, sh.NoLinks = sh.Pages <= fewPages, sh.Links == 0
			sh.Key = fingerprint(g)
			sh.Areas, sh.More = s.areasOfGraph(v.L, g)
		case err == nil:
			sh.Map = mapNone
			v.Status, v.Message = stEmpty, v.L.T("state.home.empty")
		case errors.Is(err, ErrSignIn):
			return err // the screen turns it into the state with the sign-in button
		default:
			st, _ := s.classify(v.L, err)
			sh.Map = map[string]string{stTooOld: mapTooOld, stNeedsFull: mapNeedsFull, stSlow: mapSlow}[st]
			if sh.Map == "" {
				sh.Map = mapFailed
			}
			sh.MapNote = v.L.T("shell.map." + sh.Map)
			sh.Areas, sh.More = s.areasOfFound(v.L, recent)
		}
		if v.Status == stEmpty {
			sh.Map = mapNone
		}
		sh.On = true
		return nil
	}
}

// fingerprint names a graph's shape in a few characters, so the engine finds the positions it has already worked out.
func fingerprint(g *GraphData) string {
	h := sha256.New()
	for _, n := range g.Nodes {
		h.Write([]byte(n.Path + "\x00" + n.Updated + "\x00" + strconv.Itoa(n.Degree) + "\n"))
	}
	for _, l := range g.Links {
		h.Write([]byte(strconv.Itoa(l[0]) + "," + strconv.Itoa(l[1]) + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func (s *Server) pageLink(path string) string { return s.base + "/page?path=" + url.QueryEscape(path) }

// areasOfGraph groups the pages by area, the best-linked first, as the list that stands for the Map.
func (s *Server) areasOfGraph(l *loc, g *GraphData) (out []mapArea, more int) {
	idx := make([]int, len(g.Nodes))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return g.Nodes[idx[a]].Degree > g.Nodes[idx[b]].Degree })
	by := map[string]*mapArea{}
	var order []*mapArea
	for _, i := range idx {
		n := g.Nodes[i]
		k := mapAreaOf(n.Path)
		a := by[k]
		if a == nil {
			a = &mapArea{Key: k, Label: s.areaLabel(l, k)}
			by[k] = a
			order = append(order, a)
		}
		a.N++
		if len(a.Top) < listPerArea {
			a.Top = append(a.Top, mapLink{s.pageLink(n.Path), titleOr(n.Title, n.Path)})
		} else {
			more++
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return order[a].N > order[b].N })
	for _, a := range order {
		out = append(out, *a)
	}
	return out, more
}

// areasOfFound is the same list from the recent pages, for a memory whose Map cannot be had.
func (s *Server) areasOfFound(l *loc, f []Found) (out []mapArea, more int) {
	by := map[string]*mapArea{}
	var order []*mapArea
	for _, x := range f {
		if x.Path == "" || isSystemPage(x.Path) {
			continue
		}
		k := mapAreaOf(x.Path)
		a := by[k]
		if a == nil {
			a = &mapArea{Key: k, Label: s.areaLabel(l, k)}
			by[k] = a
			order = append(order, a)
		}
		a.N++
		a.Top = append(a.Top, mapLink{s.pageLink(x.Path), titleOr(x.Title, x.Path)})
	}
	sort.SliceStable(order, func(a, b int) bool { return order[a].N > order[b].N })
	for _, a := range order {
		out = append(out, *a)
	}
	return out, 0
}

func titleOr(title, path string) string {
	if strings.TrimSpace(title) != "" {
		return title
	}
	return prettyPath(path)
}

// words are the texts the script needs, carried by the page: the script never has its own.
func words(l *loc) []mapWord {
	out := make([]mapWord, 0, len(shellJSKeys))
	for _, k := range append(append([]string{}, shellJSKeys...), aiJSKeys...) {
		out = append(out, mapWord{k, l.T(k)})
	}
	return out
}

// askHit is one page the question found: its passage with the searched words marked, as data (never markup).
type askHit struct {
	Path    string    `json:"path"`
	Href    string    `json:"href"`
	Title   string    `json:"title"`
	Area    string    `json:"area"`
	When    string    `json:"when,omitempty"`
	Snippet []askSpan `json:"snippet,omitempty"`
	// TitleMarks is the title in pieces when the searched word is in it, so it is marked there too
	TitleMarks []askSpan `json:"title_marks,omitempty"`
}

type askSpan struct {
	T string `json:"t"`
	M bool   `json:"m,omitempty"`
}

const askExcerpt = 260

// ask is the basic answer to a question: the pages the memory finds for it, each with its passage. One memory_recall in
// its default mode (the one with passages) with a small budget, one line of the log, and it writes nothing. A question
// that finds no page is an unanswered question, as it is for any assistant.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	s.jsonScreen(func(ctx context.Context, rd *Reader, r *http.Request) (map[string]any, string, error) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		f, err := rd.Recall(ctx, q)
		if err != nil {
			return nil, "", err
		}
		hits := s.hitsOf(s.loc(Snapshot{Reader: rd}), f, q)
		return map[string]any{"q": q, "count": len(hits), "hits": hits}, "", nil
	})(w, r)
}

// hitsOf is the pages a recall found as the chat shows them: each with its passage, the searched words marked.
func (s *Server) hitsOf(l *loc, f []Found, q string) []askHit {
	hits := []askHit{}
	for _, x := range f {
		if x.Path == "" || isSystemPage(x.Path) {
			continue // a document of a collection has no page to open here
		}
		h := askHit{Path: x.Path, Href: s.pageLink(x.Path), Title: titleOr(x.Title, x.Path), Area: s.areaLabel(l, mapAreaOf(x.Path))}
		if x.Updated != "" {
			h.When = l.Date(x.Updated)
		}
		if sp := highlight(h.Title, q); hasMark(sp) {
			for _, p := range sp {
				h.TitleMarks = append(h.TitleMarks, askSpan{p.Text, p.Mark})
			}
		}
		if ex := clipRunes(cleanPassage(x.Excerpt, x.Title), askExcerpt); ex != "" {
			for _, sp := range highlight(ex, q) {
				h.Snippet = append(h.Snippet, askSpan{sp.Text, sp.Mark})
			}
		}
		hits = append(hits, h)
	}
	return hits
}

const previewExcerpt = 280

// mapPreview is the start of one page as a plain sentence, for the card of a chosen point: one memory_read (a line of the
// log, as for any reading), nothing written. The text is data; the script only ever sets it as text.
func (s *Server) mapPreview(w http.ResponseWriter, r *http.Request) {
	s.jsonScreen(func(ctx context.Context, rd *Reader, r *http.Request) (map[string]any, string, error) {
		p, err := rd.Page(ctx, r.URL.Query().Get("path"))
		if err != nil {
			return nil, "", err
		}
		return map[string]any{"path": p.Path, "excerpt": pageExcerpt(p.Body, p.Title)}, "", nil
	})(w, r)
}

// pageExcerpt is the start of a page's text for a card: the front matter block is not text, so it is cut off before the
// sentence is built. Empty when the page has nothing else.
func pageExcerpt(body, title string) string {
	_, text := splitFront(body)
	return clipRunes(cleanPassage(text, title), previewExcerpt)
}

func clipRunes(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func hasMark(sp []span) bool {
	for _, p := range sp {
		if p.Mark {
			return true
		}
	}
	return false
}

var (
	passageLink   = regexp.MustCompile(`\[\[([^\]|]*)(?:\|([^\]]*))?\]\]`)
	passageOpen   = regexp.MustCompile(`\[\[[^\]]*$`) // a link the excerpt was cut inside
	passageAnchor = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	passageHead   = regexp.MustCompile(`(^|\s)#{1,6}\s`)
	passageEmph   = regexp.MustCompile("(\\*\\*|__|\\*|`)")
	passageList   = regexp.MustCompile(`(^|\s)(?:[-*>]+)(?:\s|$)`)
)

// cleanPassage turns the start of a page's markdown into the plain sentence people read: heading marks, the title the page
// repeats at its head, [[links]] (their label, or the page name as elsewhere), emphasis and list marks are gone. The result
// is data; the searched words are marked on it afterwards.
func cleanPassage(s, title string) string {
	s = passageOpen.ReplaceAllString(s, "")
	s = passageLink.ReplaceAllStringFunc(s, func(m string) string {
		g := passageLink.FindStringSubmatch(m)
		if g[2] != "" {
			return g[2]
		}
		return prettyPath(g[1])
	})
	s = passageAnchor.ReplaceAllString(s, "$1")
	s = passageHead.ReplaceAllString(s, "$1")
	s = passageEmph.ReplaceAllString(s, "")
	for i := 0; i < 2; i++ { // twice: neighbouring marks share the space between them
		s = passageList.ReplaceAllString(s, "$1")
	}
	s = strings.Join(strings.Fields(s), " ")
	if t := strings.TrimSpace(title); t != "" {
		// by runes: lower-casing changes the byte length of some letters (K Kelvin, Ω Ohm)
		sr, tn := []rune(s), utf8.RuneCountInString(t)
		if len(sr) >= tn && strings.EqualFold(string(sr[:tn]), t) {
			s = strings.TrimSpace(string(sr[tn:]))
		}
	}
	return s
}
