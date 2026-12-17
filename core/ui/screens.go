package ui

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed web/*.html
var pagesFS embed.FS

//go:embed web/*.js web/*.css web/*.woff2 web/*.svg web/favicon.ico web/*.txt
var staticFS embed.FS

func init() {
	// the system's table may not know the font type, and the page must not depend on it
	mime.AddExtensionType(".woff2", "font/woff2")
}

func staticSub() fs.FS {
	f, err := fs.Sub(staticFS, "web")
	if err != nil {
		panic(err)
	}
	return f
}

// The screens' states, the vocabulary of docs/ui-states.md. Every screen is in exactly one.
const (
	stReady       = "ready"
	stEmpty       = "empty"
	stConnecting  = "connecting"    // the core is starting, or the server is being reached
	stSigningIn   = "signing-in"    // waiting for the owner in the system browser
	stNeedsSignIn = "needs-sign-in" // the sign-in ended: a button starts it again
	stFailed      = "failed"        // the core did not start or the server cannot be reached
	stSlow        = "slow"          // the core did not answer in time
	stTooOld      = "too-old"
	stNeedsFull   = "needs-full"
	stNotFound    = "not-found"
	stError       = "error"
)

// action is the one thing a state offers: a link, or the sign-in button (Post).
type action struct {
	Label, Href string
	Post        bool
}

type connView struct {
	Where, State, AuthURL, Code string
	CanSignIn                   bool
}

type linksView struct {
	Base  string
	L     *loc
	Items []Link
}

// homeView is the first screen: what changed, what to check, what the memory could not answer.
type homeView struct {
	Recent                  []Found
	Due                     *Due
	DueN, DueMore           int
	Unanswered              []Unanswered
	UnansweredN             int
	UnStatus                string // "", "na" (needs full access) or "error"
	DueStatus               string
	ShowDue, ShowUnanswered bool
}

// view is everything a template may use. A screen fills the part that is its own.
type view struct {
	L                   *loc
	Title, Screen, Base string
	Status, Message     string
	Refresh             bool
	Conn                connView
	// Face is the octopus on an empty or failed screen ("asleep", "sigh", or none); Action is the one thing to do
	Face   string
	Action action

	Q     string
	Found []Found
	Home  homeView

	Page                          *Page
	Blocks                        []block
	Front                         string
	Origin, Until, Checked        string
	Authors                       *Authors
	AuthorsStatus, AuthorsMessage string
	Graph                         graph
	OutL, BackL, RelL             []Link

	Due        *Due
	Unanswered []Unanswered
	Groups     []actGroup

	Pages pagesView // the screen of the list of pages, sortable (pages.go)
	Shell shellView // the first screen and the Map around the canvas (shell.go)
	AI    aiView    // the settings of the answers from a model (ai_words.go)
}

var tmpl = template.Must(template.New("pages").Funcs(template.FuncMap{
	"links":   func(v *view, l []Link) linksView { return linksView{v.Base, v.L, l} },
	"hl":      highlight,
	"folder":  areaOf,
	"who":     func(l *loc, by string) string { n, _ := whoIs(l, by); return n },
	"pretty":  prettyPath,
	"words":   words,
	"aiwords": aiFormWords,
}).ParseFS(pagesFS, "web/*.html"))

// screens is the handler of everything under the secret path.
func (s *Server) screens() http.Handler {
	m := http.NewServeMux()
	m.Handle("GET /static/", http.StripPrefix("/static/", noListing(http.FileServerFS(staticSub()))))
	m.HandleFunc("GET /{$}", s.screen("home", "t.home", s.shellFill("chat")))
	m.HandleFunc("GET /search", s.screen("search", "t.search", s.search))
	m.HandleFunc("GET /page", s.screen("page", "t.page", s.page))
	m.HandleFunc("GET /neighbors", s.screen("neighbors", "t.neighbors", s.neighbors))
	m.HandleFunc("GET /due", s.screen("due", "t.due", s.due))
	m.HandleFunc("GET /unanswered", s.screen("unanswered", "t.unanswered", s.unanswered))
	m.HandleFunc("GET /activity", s.screen("activity", "t.activity", s.activity))
	m.HandleFunc("GET /pages", s.screen("pages", "t.pages", s.pagesFill))
	m.HandleFunc("GET /map", s.screen("map", "t.map", s.shellFill("map")))
	m.HandleFunc("GET /ask", s.ask)
	m.HandleFunc("GET /map/data", s.mapData)
	m.HandleFunc("GET /map/events", s.mapEvents)
	m.HandleFunc("GET /map/preview", s.mapPreview)
	m.HandleFunc("GET /activity.fragment", s.fragment)
	m.HandleFunc("GET /neighbors.json", s.jsonScreen(s.neighborsJSON))
	m.HandleFunc("GET /state.json", s.stateJSON)
	m.HandleFunc("POST /signin", s.signin)
	m.HandleFunc("GET /ai/settings", s.screen("ai", "t.ai", s.aiFill))
	m.HandleFunc("POST /ai/settings", s.settings)
	m.HandleFunc("POST /ai/answer", s.answer)
	return m
}

// loc is the language of this request: the one the owner asked for, else the database's, else English.
func (s *Server) loc(snap Snapshot) *loc {
	code := s.lang
	if code == "" && snap.Reader != nil {
		code = snap.Reader.Lang
	}
	return newLoc(code, s.now())
}

// newView names the screen and says where it reads from.
func (s *Server) newView(screen, titleKey string) (*view, Snapshot) {
	snap := s.hub.Snapshot()
	l := s.loc(snap)
	v := &view{L: l, Title: l.T(titleKey), Screen: screen, Base: s.base, Status: stReady, Conn: connView{
		Where: l.T("where.local"), State: snap.State.String(), CanSignIn: snap.State == NeedsSignIn || snap.State == Failed,
		Code: s.hub.Code()}}
	if snap.Remote {
		v.Conn.Where = l.T("where.server")
	}
	if snap.State == SigningIn || snap.State == NeedsSignIn {
		v.Conn.AuthURL = snap.AuthURL
	}
	return v, snap
}

// notReady is the state of a screen while the connection is not up.
func notReady(l *loc, snap Snapshot) (status, msg string, refresh bool) {
	switch snap.State {
	case Connecting:
		return stConnecting, l.T("state.connecting"), true
	case SigningIn:
		return stSigningIn, l.T("state.signing"), true
	case NeedsSignIn:
		return stNeedsSignIn, l.T("state.needsignin"), false
	case Failed:
		return stFailed, l.T("state.failed", maskErr(l, snap.Err)), false
	}
	return stReady, "", false
}

// screen wraps one HTML screen: the frame, the connection's state, and the way a failed call becomes a state.
func (s *Server) screen(name, titleKey string, fill func(context.Context, *Reader, *http.Request, *view) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, snap := s.newView(name, titleKey)
		code := http.StatusOK
		if snap.State != Ready {
			v.Status, v.Message, v.Refresh = notReady(v.L, snap)
		} else if err := fill(r.Context(), snap.Reader, r, v); err != nil {
			v.Status, v.Message = s.classify(v.L, err)
			if v.Status == stNotFound {
				code = http.StatusNotFound
			}
		}
		v.decorate()
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, "layout", v); err != nil {
			slog.Error("ui: draw", "screen", name, "err", err)
			http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(code)
		w.Write(buf.Bytes())
	}
}

// decorate gives a state its face and its one action: asleep when there is nothing, a sigh when the whole screen failed,
// nothing while waiting (a dimmed layout), a chip where only a part cannot be had.
func (v *view) decorate() {
	l := v.L
	switch v.Status {
	case stEmpty:
		if !(v.Screen == "search" && v.Q == "") && v.Screen != "home" {
			v.Face = "asleep"
		}
	case stFailed:
		v.Face, v.Action = "sigh", action{Label: l.T("btn.retry"), Post: true}
	case stNeedsSignIn:
		v.Action = action{Label: l.T("btn.signin"), Post: true}
	case stNotFound:
		v.Face, v.Action = "sigh", action{Label: l.T("btn.back"), Href: v.Base + "/"}
	case stError:
		v.Face, v.Action = "sigh", action{Label: l.T("btn.reload"), Href: ""}
	case stSlow:
		v.Action = action{Label: l.T("btn.reload"), Href: ""}
	}
}

// classify turns a failed call into a state and the words under it. What the core said is shown as text only.
func (s *Server) classify(l *loc, err error) (status, msg string) {
	switch {
	case errors.Is(err, ErrTooOld):
		return stTooOld, l.T("state.tooold")
	case errors.Is(err, ErrNeedsFull):
		return stNeedsFull, l.T("state.needsfull")
	case errors.Is(err, ErrSignIn):
		s.hub.Expired(err)
		return stNeedsSignIn, l.T("state.needsignin")
	case errors.Is(err, context.DeadlineExceeded):
		return stSlow, l.T("state.slow")
	}
	var ref *Refusal
	if errors.As(err, &ref) && strings.Contains(ref.Message, "no document") {
		return stNotFound, l.T("state.notfound")
	}
	return stError, maskErr(l, err)
}

// maskErr is an error as it may be shown: no credential, one short line.
func maskErr(l *loc, err error) string {
	if err == nil {
		return l.T("state.unknown")
	}
	m := strings.Join(strings.Fields(err.Error()), " ")
	if i := strings.Index(strings.ToLower(m), "bearer"); i >= 0 {
		m = m[:i] + "bearer …"
	}
	if len(m) > 300 {
		m = m[:300] + "…"
	}
	return m
}

// home is the first screen. Each part reads on its own: a part that cannot be had says so and the others still show.
func (s *Server) home(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	f, err := rd.Recent(ctx, r.URL.Query().Get("folder"), 50)
	if err != nil {
		return err
	}
	h := &v.Home
	h.Recent = f[:min(len(f), 6)]
	v.Found = h.Recent
	if len(f) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("state.home.empty")
	}
	h.ShowDue = true
	if d, err := rd.Due(ctx, ""); err == nil {
		h.Due, h.DueN = d, len(d.Expired)+len(d.ToCheck)
		h.DueMore = max(0, h.DueN-3)
	} else if errors.Is(err, ErrTooOld) {
		h.ShowDue = false
	} else {
		h.DueStatus = "error"
	}
	h.ShowUnanswered = true
	if u, err := rd.Unanswered(ctx); err == nil {
		h.Unanswered, h.UnansweredN = u[:min(len(u), 3)], len(u)
	} else if errors.Is(err, ErrNeedsFull) {
		h.UnStatus = "na"
	} else if errors.Is(err, ErrTooOld) {
		h.ShowUnanswered = false
	} else {
		h.UnStatus = "error"
	}
	return nil
}

func (s *Server) search(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	v.Q = strings.TrimSpace(r.URL.Query().Get("q"))
	if v.Q == "" {
		v.Status, v.Message = stEmpty, v.L.T("state.search.type")
		return nil
	}
	f, err := rd.Search(ctx, v.Q, 20)
	if err != nil {
		if errors.Is(err, errQuery) {
			v.Status, v.Message = stError, v.L.T("err.query", maxQuery)
			return nil
		}
		return err
	}
	v.Found = f
	if len(f) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("state.search.none")
	}
	return nil
}

func (s *Server) page(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	l := v.L
	p, err := rd.Page(ctx, r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	v.Page, v.Title = p, p.Title
	front, text := splitFront(p.Body)
	v.Front, v.Origin, v.Until, v.Checked = front, frontKey(front, "origin"), frontKey(front, "until"), frontKey(front, "checked")

	var runs []Run
	a, aerr := rd.Authors(ctx, p.Path)
	switch {
	case aerr == nil:
		v.Authors, v.AuthorsStatus = a, stReady
		runs = a.Runs
		if len(a.Runs) == 0 {
			v.AuthorsStatus, v.AuthorsMessage = stEmpty, l.T("state.page.noauthors")
		}
	case errors.Is(aerr, ErrTooOld):
		v.AuthorsStatus, v.AuthorsMessage = stTooOld, l.T("state.authors.old")
	default:
		v.AuthorsStatus, v.AuthorsMessage = s.classify(l, aerr)
	}

	resolve := func(name string) string { return resolveLink(name, p.Out) }
	href := func(path string) string { return s.base + "/page?path=" + url.QueryEscape(path) }
	first := strings.Count(p.Body[:len(p.Body)-len(text)], "\n")
	blocks := parseMarkdown(text, first, resolve, href)
	// the title is the page's own h1: not said twice
	if len(blocks) > 0 && blocks[0].Kind == "h" && blocks[0].Level == 1 && strings.EqualFold(inlineText(blocks[0].Inl), strings.TrimSpace(p.Title)) {
		blocks = blocks[1:]
	}
	annotate(blocks, runs, lineRuns(runs, strings.Count(p.Body, "\n")+1))
	v.Blocks = blocks
	return nil
}

func inlineText(in []inline) string {
	var b strings.Builder
	for _, x := range in {
		b.WriteString(x.Text)
	}
	return strings.TrimSpace(b.String())
}

// resolveLink is the page a [[name]] reaches among the links the core listed for the page; "" when none.
func resolveLink(name string, out []Link) string {
	name = strings.TrimSpace(name)
	for _, l := range out {
		p := l.Path
		if p == "" {
			continue
		}
		stem := strings.TrimSuffix(p, ".md")
		if p == name || stem == name || strings.HasSuffix(stem, "/"+strings.TrimSuffix(name, ".md")) {
			return p
		}
	}
	return ""
}

func (s *Server) neighbors(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	p, err := rd.Page(ctx, r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	p.Body = ""
	v.Page, v.Title = p, v.L.T("t.neighbors", p.Title)
	v.Graph = buildGraph(v.L, s.base, p)
	v.OutL, v.BackL, v.RelL = p.Out, p.Back, p.Rel
	if len(p.Out)+len(p.Back)+len(p.Rel) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("state.nb.empty")
	}
	return nil
}

func (s *Server) due(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	d, err := rd.Due(ctx, r.URL.Query().Get("folder"))
	if err != nil {
		return err
	}
	v.Due = d
	if len(d.Expired)+len(d.ToCheck) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("state.due.empty")
	}
	return nil
}

func (s *Server) unanswered(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	u, err := rd.Unanswered(ctx)
	if err != nil {
		return err
	}
	v.Unanswered = u
	if len(u) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("state.un.empty")
	}
	return nil
}

func (s *Server) activity(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	a, err := rd.Activity(ctx, 100)
	if err != nil {
		return err
	}
	v.Groups = humanize(v.L, s.base, a, s.titles(ctx, rd))
	if len(a) == 0 {
		v.Status, v.Message = stEmpty, v.L.T("state.act.empty")
	}
	return nil
}

// titles is the title of each page by path, for the activity to name a page as the owner knows it. It is read at most
// once a minute, so the live list does not double its own reading.
func (s *Server) titles(ctx context.Context, rd *Reader) map[string]string {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	if s.titleMap != nil && s.now().Sub(s.titleAt) < time.Minute {
		return s.titleMap
	}
	m := map[string]string{}
	if f, err := rd.Recent(ctx, "", maxLimit); err == nil {
		for _, x := range f {
			if x.Path != "" && x.Title != "" {
				m[x.Path] = x.Title
			}
		}
	}
	s.titleMap, s.titleAt = m, s.now()
	return m
}

// fragment is the activity's list alone, drawn by the page's own server, for the one script of the page to put in
// place: it parses it as a document and never runs it. Its first element says the state.
func (s *Server) fragment(w http.ResponseWriter, r *http.Request) {
	v, snap := s.newView("activity", "t.activity")
	if snap.State != Ready {
		v.Status, v.Message, _ = notReady(v.L, snap)
	} else if a, err := snap.Reader.Activity(r.Context(), 100); err != nil {
		v.Status, v.Message = s.classify(v.L, err)
	} else {
		v.Groups = humanize(v.L, s.base, a, s.titles(r.Context(), snap.Reader))
		if len(a) == 0 {
			v.Status, v.Message = stEmpty, v.L.T("state.act.empty")
		}
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "fragment", v); err != nil {
		slog.Error("ui: draw", "screen", "fragment", "err", err)
		http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// jsonScreen wraps a screen's data for designers: the same states, as JSON.
func (s *Server) jsonScreen(fill func(context.Context, *Reader, *http.Request) (map[string]any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{}
		snap := s.hub.Snapshot()
		l := s.loc(snap)
		if snap.State != Ready {
			st, msg, _ := notReady(l, snap)
			out["status"], out["message"] = st, msg
		} else if data, empty, err := fill(r.Context(), snap.Reader, r); err != nil {
			st, msg := s.classify(l, err)
			out["status"], out["message"] = st, msg
		} else {
			out = data
			out["status"] = stReady
			if empty != "" {
				out["status"] = stEmpty
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(out)
	}
}

func (s *Server) neighborsJSON(ctx context.Context, rd *Reader, r *http.Request) (map[string]any, string, error) {
	p, err := rd.Page(ctx, r.URL.Query().Get("path"))
	if err != nil {
		return nil, "", err
	}
	return map[string]any{"path": p.Path, "title": p.Title, "out": p.Out, "back": p.Back, "related": p.Rel}, "", nil
}

// stateJSON is where the connection stands, with no call to the core.
func (s *Server) stateJSON(w http.ResponseWriter, r *http.Request) {
	snap := s.hub.Snapshot()
	st, msg, _ := notReady(s.loc(snap), snap)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"connection": snap.State.String(), "status": st, "message": msg})
}

// signin is the button that starts a sign-in again; it changes nothing but the page's own connection.
func (s *Server) signin(w http.ResponseWriter, r *http.Request) {
	s.hub.SignIn(context.Background())
	http.Redirect(w, r, s.base+"/", http.StatusSeeOther)
}

// noListing answers a folder of the static files with nothing, as for any path that is not a file.
func noListing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			deny(w, http.StatusNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// span is a piece of text, marked when it holds a word the owner searched for.
type span struct {
	Text string
	Mark bool
}

// highlight splits text around the words of q (the memory found them: yellow is only ever behind those). Matching is
// by letters, case folded; q's words under two letters are ignored. A word is marked where it starts a word of the
// text (the stem rule below lets «invoice» mark «invoices»), never inside another one: «ai» is not marked in «said».
func highlight(text, q string) []span {
	re := queryRegexp(q)
	if re == nil {
		return []span{{Text: text}}
	}
	var out []span
	last, from := 0, 0
	for from <= len(text) {
		m := re.FindStringIndex(text[from:])
		if m == nil {
			break
		}
		m[0] += from
		m[1] += from
		if m[0] > 0 {
			if r, _ := utf8.DecodeLastRuneInString(text[:m[0]]); unicode.IsLetter(r) || unicode.IsDigit(r) {
				_, w := utf8.DecodeRuneInString(text[m[0]:])
				from = m[0] + w // inside a word: look again from the next letter
				continue
			}
		}
		if m[0] > last {
			out = append(out, span{Text: text[last:m[0]]})
		}
		out = append(out, span{Text: text[m[0]:m[1]], Mark: true})
		last, from = m[1], m[1]
		if m[1] == m[0] {
			break
		}
	}
	return append(out, span{Text: text[last:]})
}

// queryRegexp matches any of q's words (see highlight), nil when q has none to look for.
func queryRegexp(q string) *regexp.Regexp {
	var words []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 2 {
			// the search finds a word by its stem: «invoices» marks «invoice» too
			if len(w) > 4 && strings.HasSuffix(w, "s") {
				w = w[:len(w)-1]
			}
			words = append(words, regexp.QuoteMeta(w))
		}
	}
	if len(words) == 0 {
		return nil
	}
	re, err := regexp.Compile(`(?i)` + strings.Join(words, "|"))
	if err != nil {
		return nil
	}
	return re
}

// splitFront takes a leading front matter block (--- … ---) off a page's text.
func splitFront(body string) (front, text string) {
	rest, ok := strings.CutPrefix(body, "---\n")
	if !ok {
		return "", body
	}
	i := strings.Index(rest, "\n---")
	if i < 0 {
		return "", body
	}
	after := rest[i+len("\n---"):]
	if after != "" && after[0] != '\n' {
		return "", body
	}
	return rest[:i], strings.TrimLeft(after, "\n")
}

// frontKey is the value of a plain `key: value` line of the front matter, or empty.
func frontKey(front, key string) string {
	for _, l := range strings.Split(front, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == key {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}
