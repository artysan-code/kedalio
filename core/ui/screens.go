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
	"unicode"
)

//go:embed web/pages.html
var pagesFS embed.FS

//go:embed web/app.js web/ui.css web/tokens.css web/components.css web/*.woff2 web/*.svg web/favicon.ico web/OFL-bricolage.txt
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

type line struct {
	Heading bool
	Segs    []seg
}

type seg struct{ Text, Href string }

type linksView struct {
	Base  string
	Items []Link
}

// view is everything a template may use. A screen fills the part that is its own.
type view struct {
	Title, Screen, Base string
	Status, Message     string
	Refresh             bool
	Conn                connView
	// Face is the octopus on an empty or failed screen ("asleep", "sigh", or none); Action is the one thing to do
	Face   string
	Action action

	Q     string
	Found []Found
	Page  *Page
	Lines []line
	// Front is the page's front matter, kept out of the text; Origin, Until and Checked are the keys the memory
	// itself reads (ADR 0009) and show as chips.
	Front                         string
	Origin, Until, Checked        string
	Authors                       *Authors
	AuthorsStatus, AuthorsMessage string
	Due                           *Due
	Unanswered                    []Unanswered
	Activity                      []Activity
}

var tmpl = template.Must(template.New("pages").Funcs(template.FuncMap{
	"links": func(v *view, l []Link) linksView { return linksView{v.Base, l} },
	"hl":    highlight,
	"who": func(by string) string {
		if by == "owner" {
			return "you"
		}
		return by
	},
	"folder": func(p string) string {
		if i := strings.LastIndex(p, "/"); i > 0 {
			return p[:i]
		}
		return ""
	},
	"day": func(t string) string {
		if len(t) >= 10 {
			return t[:10]
		}
		return t
	},
}).ParseFS(pagesFS, "web/pages.html"))

// screens is the handler of everything under the secret path.
func (s *Server) screens() http.Handler {
	m := http.NewServeMux()
	m.Handle("GET /static/", http.StripPrefix("/static/", noListing(http.FileServerFS(staticSub()))))
	m.HandleFunc("GET /{$}", s.screen("home", "Pages", s.home))
	m.HandleFunc("GET /search", s.screen("search", "Search", s.search))
	m.HandleFunc("GET /page", s.screen("page", "Page", s.page))
	m.HandleFunc("GET /neighbors", s.screen("neighbors", "Neighbours", s.neighbors))
	m.HandleFunc("GET /due", s.screen("due", "To check again", s.due))
	m.HandleFunc("GET /unanswered", s.screen("unanswered", "Questions without an answer", s.unanswered))
	m.HandleFunc("GET /activity", s.screen("activity", "Activity", s.activity))
	m.HandleFunc("GET /activity.json", s.jsonScreen(s.activityJSON))
	m.HandleFunc("GET /neighbors.json", s.jsonScreen(s.neighborsJSON))
	m.HandleFunc("GET /state.json", s.stateJSON)
	m.HandleFunc("POST /signin", s.signin)
	return m
}

// newView names the screen and says where it reads from.
func (s *Server) newView(screen, title string) (*view, Snapshot) {
	snap := s.hub.Snapshot()
	v := &view{Title: title, Screen: screen, Base: s.base, Status: stReady, Conn: connView{
		Where: "this computer", State: snap.State.String(), CanSignIn: snap.State == NeedsSignIn || snap.State == Failed,
		Code: s.hub.Code()}}
	if snap.Remote {
		v.Conn.Where = "a server"
	}
	if snap.State == SigningIn || snap.State == NeedsSignIn {
		v.Conn.AuthURL = snap.AuthURL
	}
	return v, snap
}

// notReady is the state of a screen while the connection is not up.
func notReady(snap Snapshot) (status, msg string, refresh bool) {
	switch snap.State {
	case Connecting:
		return stConnecting, "Connecting…", true
	case SigningIn:
		return stSigningIn, "Waiting for you to sign in, in the window that opened.", true
	case NeedsSignIn:
		return stNeedsSignIn, "The sign-in ended. Sign in again to go on.", false
	case Failed:
		return stFailed, "Could not connect: " + maskErr(snap.Err), false
	}
	return stReady, "", false
}

// screen wraps one HTML screen: the frame, the connection's state, and the way a failed call becomes a state.
func (s *Server) screen(name, title string, fill func(context.Context, *Reader, *http.Request, *view) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, snap := s.newView(name, title)
		code := http.StatusOK
		if snap.State != Ready {
			v.Status, v.Message, v.Refresh = notReady(snap)
		} else if err := fill(r.Context(), snap.Reader, r, v); err != nil {
			v.Status, v.Message = s.classify(err)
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
	switch v.Status {
	case stEmpty:
		if !(v.Screen == "search" && v.Q == "") {
			v.Face = "asleep"
		}
	case stFailed:
		v.Face, v.Action = "sigh", action{Label: "Try again", Post: true}
	case stNeedsSignIn:
		v.Action = action{Label: "Sign in", Post: true}
	case stNotFound:
		v.Face, v.Action = "sigh", action{Label: "Back to the pages", Href: v.Base + "/"}
	case stError:
		v.Face, v.Action = "sigh", action{Label: "Reload", Href: ""}
	case stSlow:
		v.Action = action{Label: "Reload", Href: ""}
	}
}

// classify turns a failed call into a state and the words under it. What the core said is shown as text only.
func (s *Server) classify(err error) (status, msg string) {
	switch {
	case errors.Is(err, ErrTooOld):
		return stTooOld, "This core is too old for this screen (it needs Kedalio 1.8.0 or later)."
	case errors.Is(err, ErrNeedsFull):
		return stNeedsFull, "This screen is the owner's own reading of the log: it needs a sign-in with full access."
	case errors.Is(err, ErrSignIn):
		s.hub.Expired(err)
		return stNeedsSignIn, "The sign-in ended. Sign in again to go on."
	case errors.Is(err, context.DeadlineExceeded):
		return stSlow, "The core did not answer in time. Reload to try again."
	}
	var ref *Refusal
	if errors.As(err, &ref) && strings.Contains(ref.Message, "no document") {
		return stNotFound, "There is no such page."
	}
	return stError, maskErr(err)
}

// maskErr is an error as it may be shown: no credential, one short line.
func maskErr(err error) string {
	if err == nil {
		return "unknown error"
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

func (s *Server) home(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	f, err := rd.Recent(ctx, r.URL.Query().Get("folder"), 50)
	if err != nil {
		return err
	}
	v.Found = f
	if len(f) == 0 {
		v.Status, v.Message = stEmpty, "The memory holds no pages here yet."
	}
	return nil
}

func (s *Server) search(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	v.Q = strings.TrimSpace(r.URL.Query().Get("q"))
	if v.Q == "" {
		v.Status, v.Message = stEmpty, "Type a few words to search."
		return nil
	}
	f, err := rd.Search(ctx, v.Q, 20)
	if err != nil {
		var ref *Refusal
		if !errors.As(err, &ref) && strings.Contains(err.Error(), "a search is") {
			v.Status, v.Message = stError, err.Error()
			return nil
		}
		return err
	}
	v.Found = f
	if len(f) == 0 {
		v.Status, v.Message = stEmpty, "Nothing found. The question is kept in the list of questions without an answer."
	}
	return nil
}

var wikiLink = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]*))?\]\]`)

// bodyLines is a page's text as lines of escaped text and links. [[name]] becomes a link only when one of the links
// the core listed for the page resolves it; any other text stays text.
func (s *Server) bodyLines(body string, out []Link) []line {
	resolve := func(name string) string {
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
	var lines []line
	for _, raw := range strings.Split(body, "\n") {
		var l []seg
		last := 0
		for _, m := range wikiLink.FindAllStringSubmatchIndex(raw, -1) {
			l = append(l, seg{Text: raw[last:m[0]]})
			name := raw[m[2]:m[3]]
			label := name
			if m[4] >= 0 && raw[m[4]:m[5]] != "" {
				label = raw[m[4]:m[5]]
			}
			if p := resolve(name); p != "" {
				l = append(l, seg{Text: label, Href: s.base + "/page?path=" + url.QueryEscape(p)})
			} else {
				l = append(l, seg{Text: raw[m[0]:m[1]]})
			}
			last = m[1]
		}
		l = append(l, seg{Text: raw[last:]})
		lines = append(lines, line{Heading: strings.HasPrefix(raw, "#"), Segs: l})
	}
	return lines
}

func (s *Server) page(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	p, err := rd.Page(ctx, r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	v.Page, v.Title = p, p.Title
	front, text := splitFront(p.Body)
	v.Front, v.Origin, v.Until, v.Checked = front, frontKey(front, "origin"), frontKey(front, "until"), frontKey(front, "checked")
	v.Lines = s.bodyLines(text, p.Out)
	a, err := rd.Authors(ctx, p.Path)
	switch {
	case err == nil:
		v.Authors, v.AuthorsStatus = a, stReady
		if len(a.Runs) == 0 {
			v.AuthorsStatus, v.AuthorsMessage = stEmpty, "No line has a recorded author."
		}
	case errors.Is(err, ErrTooOld):
		v.AuthorsStatus, v.AuthorsMessage = stTooOld, "This core is too old to say who wrote each line."
	default:
		v.AuthorsStatus, v.AuthorsMessage = s.classify(err)
	}
	return nil
}

func (s *Server) neighbors(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	p, err := rd.Page(ctx, r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	p.Body = ""
	v.Page, v.Title = p, "Neighbours of "+p.Title
	if len(p.Out)+len(p.Back)+len(p.Rel) == 0 {
		v.Status, v.Message = stEmpty, "This page has no links in or out."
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
		v.Status, v.Message = stEmpty, "Nothing is past its date or waiting to be checked."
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
		v.Status, v.Message = stEmpty, "No question is waiting for an answer."
	}
	return nil
}

func (s *Server) activity(ctx context.Context, rd *Reader, r *http.Request, v *view) error {
	a, err := rd.Activity(ctx, 100)
	if err != nil {
		return err
	}
	v.Activity = a
	if len(a) == 0 {
		v.Status, v.Message = stEmpty, "Nothing has been read or written yet."
	}
	return nil
}

// jsonScreen wraps a screen's data for the one script of the page and for designers: the same states, as JSON.
func (s *Server) jsonScreen(fill func(context.Context, *Reader, *http.Request) (map[string]any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{}
		snap := s.hub.Snapshot()
		if snap.State != Ready {
			st, msg, _ := notReady(snap)
			out["status"], out["message"] = st, msg
		} else if data, empty, err := fill(r.Context(), snap.Reader, r); err != nil {
			st, msg := s.classify(err)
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

func (s *Server) activityJSON(ctx context.Context, rd *Reader, r *http.Request) (map[string]any, string, error) {
	a, err := rd.Activity(ctx, 100)
	if err != nil {
		return nil, "", err
	}
	empty := ""
	if len(a) == 0 {
		empty = "empty"
	}
	return map[string]any{"activity": a}, empty, nil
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
	st, msg, _ := notReady(snap)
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
// by letters, case folded; q's words under two letters are ignored.
func highlight(text, q string) []span {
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
		return []span{{Text: text}}
	}
	re, err := regexp.Compile(`(?i)` + strings.Join(words, "|"))
	if err != nil {
		return []span{{Text: text}}
	}
	var out []span
	last := 0
	for _, m := range re.FindAllStringIndex(text, -1) {
		if m[0] > last {
			out = append(out, span{Text: text[last:m[0]]})
		}
		out = append(out, span{Text: text[m[0]:m[1]], Mark: true})
		last = m[1]
	}
	return append(out, span{Text: text[last:]})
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
