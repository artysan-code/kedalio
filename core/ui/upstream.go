// Package ui is `kedalio-core ui`: a page on the owner's computer that reads the memory over MCP (ADR 0010). It speaks to
// a core the way any client does, through a fixed list of read calls; the browser never names a tool.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"kedalio/protocol"
)

// Limits on what a browser request may ask for: the page's server builds every call from these, never from raw input.
const (
	maxQuery  = 300
	maxPath   = 300
	maxLimit  = 200
	pageChars = 60000 // a page's body is read in one piece up to this; the rest is said to be cut
)

// errQuery: a search of no words, or of too many.
var errQuery = errors.New("a search is 1 to 300 characters")

// Errors a screen shows as states, not as a broken page (docs/ui-states.md).
var (
	// ErrTooOld: the core does not know what the screen asks (before 1.8.0 for due, activity, unanswered and authors).
	ErrTooOld = errors.New("this core is too old for this screen")
	// ErrNeedsFull: the core refuses the owner's reading of the log to a client with less than full access.
	ErrNeedsFull = errors.New("this screen needs a client with full access")
	// ErrSignIn: the server does not accept the sign-in any more.
	ErrSignIn = errors.New("sign-in needed")
)

// Caller is what a connection offers: one tool call, its answer as the JSON text the core sent. It is what the tests
// replace; the two real ones are a child `kedalio-core stdio` and a server's /mcp.
type Caller interface {
	Call(ctx context.Context, tool string, args any) (json.RawMessage, error)
	// Tools lists what the core offers, for the caps of older cores.
	Tools(ctx context.Context) ([]*sdk.Tool, error)
	// Language is the language the core says its memory is in, as a code: «it», «en».
	Language() string
	Close() error
}

// Caps is which screens this core can serve, worked out from its own tool schemas so an old server gets a state, not
// an error page.
type Caps struct {
	Due, Activity, Unanswered, Authors, Graph bool
	Version                                   string
}

// capsOf reads the `what` choices of memory_list and the `authors` argument of memory_read from the tool list.
func capsOf(tools []*sdk.Tool) Caps {
	var c Caps
	for _, t := range tools {
		props := schemaProps(t.InputSchema)
		switch t.Name {
		case "memory_list":
			for _, w := range enumOf(props["what"]) {
				switch w {
				case "due":
					c.Due = true
				case "activity":
					c.Activity = true
				case "unanswered":
					c.Unanswered = true
				case "graph":
					c.Graph = true
				}
			}
		case "memory_read":
			_, c.Authors = props["authors"]
		}
	}
	return c
}

// schemaProps is the properties of a tool's input schema, whatever Go type the SDK handed us.
func schemaProps(schema any) map[string]any {
	b, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var s struct {
		Properties map[string]any `json:"properties"`
	}
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return s.Properties
}

func enumOf(prop any) []string {
	m, ok := prop.(map[string]any)
	if !ok {
		return nil
	}
	var out []string
	if list, ok := m["enum"].([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// Reader is the page's whole view of a core: one method per screen, each a fixed read call.
type Reader struct {
	c    Caller
	Caps Caps
	// Lang is the database's language ("it" or "en"): the page speaks it.
	Lang string
}

// NewReader detects what the core can do.
func NewReader(ctx context.Context, c Caller) (*Reader, error) {
	tools, err := c.Tools(ctx)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, Caps: capsOf(tools), Lang: c.Language()}, nil
}

// Close ends the connection (a child core is stopped).
func (r *Reader) Close() error { return r.c.Close() }

// get calls a tool and decodes its JSON answer into out.
func (r *Reader) get(ctx context.Context, tool string, args, out any) error {
	raw, err := r.c.Call(ctx, tool, args)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("the core's answer to %s is not what this page expects: %w", tool, err)
	}
	return nil
}

// Found is one hit of a search or one line of the recent pages.
type Found struct {
	Path    string `json:"path,omitempty"` // empty for a document of a collection: it has no page to open here
	Title   string `json:"title"`
	By      string `json:"by,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Updated string `json:"updated,omitempty"`
	Rev     int    `json:"rev,omitempty"`
	// Document and Collection name where a hit is that is not a page.
	Document   string `json:"document,omitempty"`
	Collection string `json:"collection,omitempty"`
	Origin     string `json:"origin,omitempty"`
	// Text is what a model may be given for this page: the page whole when it is short, else its passages. Only Recall
	// fills it, and it is never sent to the browser as it is.
	Text string `json:"-"`
}

// Search is memory_recall in search mode: by words (and by meaning when the core has an embeddings server).
func (r *Reader) Search(ctx context.Context, q string, limit int) ([]Found, error) {
	q = strings.TrimSpace(q)
	if !validQuery(q) {
		return nil, errQuery
	}
	var out struct {
		Results []Found `json:"results"`
	}
	if err := r.get(ctx, "memory_recall", protocol.MemoryRecall{Query: q, Mode: "search", Limit: clamp(limit, 1, 50, 20)}, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// validQuery: 1 to maxQuery characters (the field's maxlength counts characters, not bytes), no control character: the
// same refusal as checkPath's, before anything goes to the core.
func validQuery(q string) bool {
	n := utf8.RuneCountInString(q)
	if q == "" || n > maxQuery || !utf8.ValidString(q) {
		return false
	}
	return !strings.ContainsFunc(q, unicode.IsControl)
}

// recallBudget is the tokens a question asks of the memory: a few passages to show, not an answer to write.
const (
	recallBudget  = 1200
	recallWindow  = 160 // characters of a page's body shown when the memory gave no passage for it
	recallMaxHits = 20
)

// Recall is memory_recall in its default mode, the one assistants use: the pages for a question, each with the passages
// the memory chose. One call, one line of the log. A page with no passage shows a window of its body around the first
// word asked for, or its beginning; a document of a collection has no page to open and is left out.
func (r *Reader) Recall(ctx context.Context, q string) ([]Found, error) {
	q = strings.TrimSpace(q)
	if !validQuery(q) {
		return nil, errQuery
	}
	var out struct {
		Pages []struct {
			Path     string `json:"path"`
			Title    string `json:"title"`
			By       string `json:"by"`
			Kind     string `json:"kind"`
			Body     string `json:"body"`
			Origin   string `json:"origin"`
			Passages []struct {
				Text string `json:"text"`
			} `json:"passages"`
		} `json:"pages"`
	}
	if err := r.get(ctx, "memory_recall", protocol.MemoryRecall{Query: q, Budget: recallBudget}, &out); err != nil {
		return nil, err
	}
	re := queryRegexp(q)
	found := []Found{}
	for _, p := range out.Pages {
		if p.Path == "" || len(found) >= recallMaxHits {
			continue
		}
		f := Found{Path: p.Path, Title: p.Title, By: p.By, Kind: p.Kind, Origin: p.Origin}
		// the first passage that has one of the words, else the first: the memory ranks them
		for _, ps := range p.Passages {
			if f.Excerpt == "" || (re != nil && re.MatchString(ps.Text) && !re.MatchString(f.Excerpt)) {
				f.Excerpt = ps.Text
			}
		}
		if strings.TrimSpace(f.Excerpt) == "" {
			f.Excerpt = bodyWindow(p.Body, re, recallWindow)
		}
		var texts []string
		for _, ps := range p.Passages {
			texts = append(texts, ps.Text)
		}
		f.Text = answerText(p.Body, p.Title, texts)
		found = append(found, f)
	}
	return found, nil
}

// bodyWindow is about n characters of a page's text around the first match of re, or from its beginning.
func bodyWindow(body string, re *regexp.Regexp, n int) string {
	_, text := splitFront(body)
	text = strings.Join(strings.Fields(text), " ")
	rs := []rune(text)
	if len(rs) <= n {
		return text
	}
	start := 0
	if re != nil {
		if m := re.FindStringIndex(text); m != nil {
			start = max(0, utf8.RuneCountInString(text[:m[0]])-n/3)
		}
	}
	end := min(len(rs), start+n)
	out := string(rs[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(rs) {
		out += "…"
	}
	return out
}

// Recent lists the newest pages, optionally under a folder.
func (r *Reader) Recent(ctx context.Context, folder string, limit int) ([]Found, error) {
	var out struct {
		Documents []Found `json:"documents"`
	}
	if len(folder) > maxPath {
		return nil, errors.New("folder too long")
	}
	if err := r.get(ctx, "memory_list", protocol.MemoryList{Folder: folder, Limit: clamp(limit, 1, maxLimit, 50)}, &out); err != nil {
		return nil, err
	}
	return out.Documents, nil
}

// Link is a page another page links to, or from: a path, and a relation when it has one.
type Link struct {
	Path    string `json:"path,omitempty"`
	Target  string `json:"target,omitempty"` // a link that resolves to no page
	Rel     string `json:"rel,omitempty"`
	From    string `json:"from,omitempty"` // a related page: who relates to this one
	Missing bool   `json:"missing,omitempty"`
}

// Page is memory_read: the page and its links both ways.
type Page struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Kind    string `json:"kind,omitempty"`
	By      string `json:"by,omitempty"`
	Body    string `json:"body"`
	Rev     int    `json:"rev"`
	Updated string `json:"updated"`
	// Cut is set when the body is a piece of the page.
	Cut   string `json:"truncated,omitempty"`
	Total int    `json:"total_chars,omitempty"`
	Out   []Link
	Back  []Link
	Rel   []Link
	More  map[string]int
}

// Page reads one page with its neighbours.
func (r *Reader) Page(ctx context.Context, path string) (*Page, error) {
	if err := checkPath(path); err != nil {
		return nil, err
	}
	room := pageChars
	var raw struct {
		Page
		Links struct {
			Out     []json.RawMessage `json:"out"`
			Back    json.RawMessage   `json:"back"`
			Related json.RawMessage   `json:"related"`
			More    map[string]int    `json:"more"`
		} `json:"links"`
	}
	if err := r.get(ctx, "memory_read", protocol.MemoryRead{Path: path, Links: true, MaxChars: &room}, &raw); err != nil {
		return nil, err
	}
	p := raw.Page
	for _, o := range raw.Links.Out {
		var s string
		if json.Unmarshal(o, &s) == nil {
			p.Out = append(p.Out, Link{Path: s})
			continue
		}
		var l Link
		if json.Unmarshal(o, &l) == nil {
			p.Out = append(p.Out, l)
		}
	}
	var back []string
	if json.Unmarshal(raw.Links.Back, &back) == nil {
		for _, b := range back {
			p.Back = append(p.Back, Link{Path: b})
		}
	}
	var rel []struct {
		From string `json:"from"`
		Rel  string `json:"rel"`
	}
	if json.Unmarshal(raw.Links.Related, &rel) == nil {
		for _, x := range rel {
			p.Rel = append(p.Rel, Link{Path: x.From, Rel: x.Rel})
		}
	}
	p.More = raw.Links.More
	return &p, nil
}

// Run is consecutive lines of a page that came in the same revision.
type Run struct {
	Text          string `json:"text"`
	Lines         int    `json:"lines"`
	By            string `json:"by,omitempty"`
	Day           string `json:"day,omitempty"`
	Rev           int    `json:"rev,omitempty"`
	Path          string `json:"path,omitempty"`
	UnknownBefore string `json:"unknown_before,omitempty"`
}

// Authors is memory_read authors: who wrote each run of lines, and when.
type Authors struct {
	Path    string `json:"path"`
	Rev     int    `json:"rev"`
	Compare int    `json:"revisions_compared"`
	Runs    []Run  `json:"authors"`
	Note    string `json:"note,omitempty"`
	Cut     string `json:"truncated,omitempty"`
}

// Authors reads who wrote each run of lines of a page.
func (r *Reader) Authors(ctx context.Context, path string) (*Authors, error) {
	if !r.Caps.Authors {
		return nil, ErrTooOld
	}
	if err := checkPath(path); err != nil {
		return nil, err
	}
	zero := 0
	var a Authors
	if err := r.get(ctx, "memory_read", protocol.MemoryRead{Path: path, Authors: true, MaxChars: &zero}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// Due is memory_list what=due: pages past their date and pages not checked for long.
type Due struct {
	Expired []struct {
		Path  string `json:"path"`
		Title string `json:"title"`
		Until string `json:"until"`
	} `json:"expired"`
	ToCheck []struct {
		Path    string `json:"path"`
		Title   string `json:"title"`
		Checked string `json:"checked,omitempty"`
		Origin  string `json:"origin,omitempty"`
		Days    int    `json:"days,omitempty"`
	} `json:"to_check"`
	More string `json:"more,omitempty"`
}

// Due lists what to check again.
func (r *Reader) Due(ctx context.Context, folder string) (*Due, error) {
	if !r.Caps.Due {
		return nil, ErrTooOld
	}
	if len(folder) > maxPath {
		return nil, errors.New("folder too long")
	}
	var d Due
	if err := r.get(ctx, "memory_list", protocol.MemoryList{What: "due", Folder: folder, Limit: maxLimit}, &d); err != nil {
		return nil, err
	}
	// a page past its date is not listed twice because it was never checked either
	past := map[string]bool{}
	for _, e := range d.Expired {
		past[e.Path] = true
	}
	kept := d.ToCheck[:0]
	for _, c := range d.ToCheck {
		if !past[c.Path] {
			kept = append(kept, c)
		}
	}
	d.ToCheck = kept
	return &d, nil
}

// Unanswered is a question the memory had no answer for, with how many times it was asked.
type Unanswered struct {
	Question string `json:"question"`
	Count    int    `json:"count"`
	LastDay  string `json:"last_day"`
}

// Unanswered lists the questions without an answer, the owner's reading only.
func (r *Reader) Unanswered(ctx context.Context) ([]Unanswered, error) {
	if !r.Caps.Unanswered {
		return nil, ErrTooOld
	}
	var out struct {
		Unanswered []Unanswered `json:"unanswered"`
	}
	if err := r.get(ctx, "memory_list", protocol.MemoryList{What: "unanswered", Limit: maxLimit}, &out); err != nil {
		return nil, err
	}
	return out.Unanswered, nil
}

// Activity is one line of the log: what a client read or wrote, never the content.
type Activity struct {
	At      string   `json:"at"`
	By      string   `json:"by"`
	Tool    string   `json:"tool"`
	Op      string   `json:"op,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Outcome string   `json:"outcome,omitempty"`
	MS      int      `json:"ms"`
}

// Activity lists the newest lines of the log.
func (r *Reader) Activity(ctx context.Context, limit int) ([]Activity, error) {
	if !r.Caps.Activity {
		return nil, ErrTooOld
	}
	var out struct {
		Activity []Activity `json:"activity"`
	}
	if err := r.get(ctx, "memory_list", protocol.MemoryList{What: "activity", Limit: maxLimit}, &out); err != nil {
		return nil, err
	}
	// the page's own readings (the log, the graph, the recent list) are lines of the log: shown, the list would only ever show
	// its own polling. A declared compromise: the recent list sends no op, so an assistant's own memory_list with none is
	// left out of the log too (documented in docs/ui-states.md)
	rows := out.Activity[:0]
	for _, a := range out.Activity {
		if a.Tool == "memory_list" && (a.Op == "activity" || a.Op == "graph" || a.Op == "") {
			continue
		}
		rows = append(rows, a)
	}
	// the page's polls are taken out of what was read, so ask for more than is shown
	return rows[:min(len(rows), clamp(limit, 1, maxLimit, 100))], nil
}

func clamp(n, lo, hi, def int) int {
	if n == 0 {
		return def
	}
	return min(max(n, lo), hi)
}

// checkPath refuses what is not a page path before it goes anywhere.
func checkPath(p string) error {
	switch {
	case p == "" || len(p) > maxPath:
		return fmt.Errorf("a path is 1 to %d characters", maxPath)
	case strings.ContainsAny(p, "\x00\r\n"):
		return errors.New("not a page path")
	}
	return nil
}
