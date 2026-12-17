package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestShellHomeIsTheQuestionWithTheMapBehindIt(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	b := p.get("/").Body.String()
	for _, want := range []string{
		`data-state="ready"`, `data-map="ready"`, `id="q"`, `id="map"`, `id="scrim"`,
		`/static/gl.js`, `/static/map3d.js`, `/static/shell.js`, `/static/shell.css`,
		`href="` + p.base + `/pages"`, `href="` + p.base + `/activity"`,
		`href="` + p.base + `/page?path=projects%2Finvoices.md"`, "App fatture", `data-k="shell.pv.open"`, `id="palette"`,
	} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in\n%s", want, b)
		}
	}
	if strings.Contains(b, "<img src=x") {
		t.Errorf("a title became markup:\n%s", b)
	}
	if strings.Contains(b, "style=") || strings.Contains(b, "<script>") {
		t.Errorf("inline style or script")
	}
	// the other screens are text on one line: Due, Unanswered, Pages, Activity; the Map and the list are not among them
	if n := strings.Count(b, `class="chip-link"`); n < 2 || n > 5 || strings.Contains(b, `id="chip-map"`) || strings.Contains(b, `id="chip-list"`) ||
		strings.Contains(b, `id="mapbar"`) || strings.Contains(b, `id="btn-ask"`) || strings.Contains(b, "basic answer") {
		t.Errorf("too many commands under the question: %d links", n)
	}
	// the model is chosen in the settings only: no picker of any kind on the home, and the AI chip is one plain link there
	if strings.Contains(b, "<select") || strings.Contains(b, "<datalist") || strings.Contains(b, "<textarea") ||
		strings.Contains(b, ` list="`) || strings.Contains(b, `name="model"`) || strings.Count(b, "<input") != 3 /* palette, question, list filter */ {
		t.Errorf("the first screen holds a field that is not the question, the palette or the list filter:\n%s", b)
	}
	if n := strings.Count(b, p.base+"/ai/"); n != 1 || !strings.Contains(b, `<a class="chip-link" href="`+p.base+`/ai/settings">`) {
		t.Errorf("the model chip must be one link to …/ai/settings and nothing else of the model: %d", n)
	}
	for _, gone := range []string{"map.js", "map-worker.js", "map.css", "provider"} {
		// ADR 0012 adds one chip to the settings of the answers from a model (its word «model» is there); a model picker
		// or a provider is never on this screen: they are in the settings
		if strings.Contains(b, "/"+gone) || (gone == "provider" && strings.Contains(strings.ToLower(b), "provider")) || strings.Contains(b, "<select") {
			t.Errorf("%q has no place in the first screen", gone)
		}
	}
}

func TestShellEveryLinkKeepsTheSecretPath(t *testing.T) {
	m := &mapCaller{graph: mapSample}
	p := mapServer(t, m)
	href := regexp.MustCompile(`(?:href|src)="([^"]*)"`)
	for _, path := range []string{"/", "/map"} {
		for _, x := range href.FindAllStringSubmatch(p.get(path).Body.String(), -1) {
			if u := x[1]; !strings.HasPrefix(u, p.base+"/") && !strings.HasPrefix(u, "#") {
				t.Errorf("%s: %q leaves the secret path", path, u)
			}
		}
	}
}

func TestShellMapScreenStartsOnTheMap(t *testing.T) {
	p := mapServer(t, &mapCaller{graph: mapSample})
	b := p.get("/map").Body.String()
	if !strings.Contains(b, `data-mode="map"`) || !strings.Contains(b, `class="shell map"`) || !strings.Contains(b, `data-map="ready"`) {
		t.Errorf("the Map on the whole screen:\n%s", b)
	}
	if h := p.get("/").Body.String(); !strings.Contains(h, `data-mode="chat"`) {
		t.Error("the first screen starts on the question")
	}
}

func TestShellStates(t *testing.T) {
	few := `{"nodes":[["a.md","A","2026-01-01",1],["b.md","B","2026-01-02",1]],"links":[[0,1]],"total":2}`
	cases := []struct {
		name    string
		m       *mapCaller
		state   string // the state of the screen
		mapSt   string // the state of the part behind the question
		want    []string
		noCanv  bool
		hasList bool
	}{
		{"few pages", &mapCaller{graph: few}, "ready", "ready", []string{`data-few="true"`, `id="mapnote"`}, false, true},
		{"no links", &mapCaller{graph: `{"nodes":[["a.md","A","2026-01-01",0],["b/c.md","C","2026-01-02",0]],"links":[],"total":2}`}, "ready", "ready", []string{`data-nolinks="true"`}, false, true},
		{"no pages", &mapCaller{graph: `{"nodes":[],"links":[],"total":0,"more":false}`}, "empty", "empty", []string{"face-asleep.svg", `id="q"`}, true, false},
		{"needs full", &mapCaller{err: fmt.Errorf("%w: what: this is the owner's reading", ErrNeedsFull)}, "ready", "needs-full", []string{"needs full access"}, true, true},
		{"too old", &mapCaller{err: ErrTooOld}, "ready", "too-old", []string{"needs a newer server"}, true, true},
		{"slow", &mapCaller{err: context.DeadlineExceeded}, "ready", "slow", []string{"slow to answer"}, true, true},
		{"error", &mapCaller{err: &Refusal{Message: "the store is closed"}}, "ready", "error", []string{"could not be read"}, true, true},
	}
	for _, c := range cases {
		p := mapServer(t, c.m)
		b := p.get("/").Body.String()
		for _, w := range append(c.want, `data-state="`+c.state+`"`, `data-map="`+c.mapSt+`"`, `id="q"`) {
			if !strings.Contains(b, w) {
				t.Errorf("%s: missing %q in\n%s", c.name, w, b)
			}
		}
		if c.noCanv && (strings.Contains(b, `id="map"`) || strings.Contains(b, "map3d.js")) {
			t.Errorf("%s: a canvas where there is nothing to draw", c.name)
		}
		if has := strings.Contains(b, `id="maplist"`); has != c.hasList {
			t.Errorf("%s: list present = %v", c.name, has)
		}
		if c.hasList && c.noCanv && !strings.Contains(b, `class="shell nomap"`) {
			t.Errorf("%s: the list is not in place of the Map", c.name)
		}
	}
}

func TestShellOfAnOldCoreStillWorks(t *testing.T) {
	r := startCore(t)
	r.Caps = Caps{} // a core before the graph tool
	p := newPage(t, fixtureHub(r))
	p.enter()
	b := p.get("/").Body.String()
	if !strings.Contains(b, `data-map="too-old"`) || !strings.Contains(b, `id="q"`) || !strings.Contains(b, "Garden") {
		t.Errorf("the first screen of an old core:\n%s", b)
	}
	if d := p.get("/map/data").Body.String(); !strings.Contains(d, "too-old") {
		t.Errorf("/map/data of an old core: %s", d)
	}
}

func TestShellFailedConnectionKeepsTheStateScreens(t *testing.T) {
	p := newPage(t, &Hub{state: NeedsSignIn, err: ErrSignIn, reader: &Reader{}})
	p.enter()
	b := p.get("/").Body.String()
	if !strings.Contains(b, `data-state="needs-sign-in"`) || !strings.Contains(b, `action="`+p.base+`/signin"`) || strings.Contains(b, `id="map"`) {
		t.Errorf("an expired sign-in:\n%s", b)
	}
}

func TestShellChipsCarryTheRealNumbers(t *testing.T) {
	// a plain core has nothing to check and no unanswered question: no number is invented
	b := mapServer(t, &mapCaller{graph: mapSample}).get("/").Body.String()
	if strings.Contains(b, "<b>") || !strings.Contains(b, "To check") || !strings.Contains(b, "Unanswered") {
		t.Errorf("the chips of an idle memory:\n%s", b)
	}
	// the numbers are the ones the core gave: 4 pages to check, 3 questions
	r := startCore(t)
	r.c = galleryCaller{Caller: r.c, now: time.Now()}
	m := &mapCaller{graph: mapSample, Caller: r.c}
	r.c = m
	r.Caps.Graph = true
	p := newPage(t, fixtureHub(r))
	p.enter()
	b = p.get("/").Body.String()
	for _, want := range []string{`To check <b>7</b>`, `Unanswered <b>3</b>`} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in\n%s", want, b)
		}
	}
}

func TestShellItalian(t *testing.T) {
	p := mapServer(t, &mapCaller{graph: mapSample})
	p.Server.lang = "it"
	b := p.get("/").Body.String()
	for _, want := range []string{`<html lang="it">`, "Chiedi alla tua memoria", "Vedi come elenco", "Da ricontrollare", "Senza risposta", "Attività", `data-k="shell.found.other">%d pagine trovate`} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestShellWordsAreInBothLanguages(t *testing.T) {
	for k, w := range shellWords {
		if w[0] == "" || w[1] == "" {
			t.Errorf("%s has no %v", k, w)
		}
	}
	for _, k := range shellJSKeys {
		if _, ok := cat[k]; !ok {
			t.Errorf("the script needs %s, which has no words", k)
		}
	}
}

func TestPaletteIsOnEveryScreenAndTheMapOnlyOnTheShell(t *testing.T) {
	p := mapServer(t, &mapCaller{graph: mapSample})
	for _, path := range []string{"/", "/map", "/pages", "/due", "/unanswered", "/activity", "/search?q=beans", "/page?path=projects/garden.md"} {
		b := p.get(path).Body.String()
		if !strings.Contains(b, `id="palette"`) || !strings.Contains(b, "/static/shell.js") {
			t.Errorf("%s: no command palette", path)
		}
		shell := path == "/" || path == "/map"
		if strings.Contains(b, "/static/map3d.js") != shell {
			t.Errorf("%s: the Map engine is %v on a screen that is not the shell's", path, !shell)
		}
	}
}

type searchCaller struct {
	mapCaller
	n int
}

func (s *searchCaller) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	if tool == "memory_recall" {
		s.n++
		// the shape of memory_recall in its default mode: pages with their passages, and the body for the pages with none
		return json.RawMessage(`{"query":"fatture","pages":[
{"path":"projects/invoices.md","title":"<b>App fatture</b>","body":"# x\n\nthe body","passages":[{"title":"t","text":"Le fatture si emettono in euro, con <script>alert(1)</script> IVA al 22%."}]},
{"path":"garden.md","title":"","body":"Prima riga del giardino, con le fave e i piselli. Ho scritto tante cose prima di arrivare al punto, che e' lontano dall'inizio della pagina. Le fatture del vivaio sono pagate, con ricevuta allegata. E poi ancora altre righe che non servono a nessuno, scritte per allungare il testo oltre la finestra."},
{"path":"projects/shed.md","title":"Shed","body":"nothing about it here at all"},
{"path":"views/today.md","title":"Today","body":"fatture, a saved view of the core"}],
"documents":[{"title":"A document with no page","text":"fatture"}],"related":[]}`), nil
	}
	return s.mapCaller.Call(ctx, tool, args)
}

func TestAskIsTheSearchAsDataAndNothingElse(t *testing.T) {
	m := &searchCaller{mapCaller: mapCaller{graph: mapSample}}
	r := startCore(t)
	m.Caller = r.c
	r.c = m
	r.Caps.Graph = true
	p := newPage(t, fixtureHub(r))
	p.enter()
	w := p.get("/ask?q=" + url.QueryEscape("fatture"))
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
	var out struct {
		Status string
		Q      string
		Count  int
		Hits   []struct {
			Path, Href, Title, Area, When string
			Snippet                       []struct {
				T string
				M bool
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err, w.Body.String())
	}
	if out.Status != "ready" || out.Count != 3 || len(out.Hits) != 3 || out.Q != "fatture" || m.n != 1 {
		t.Fatalf("%+v (searches: %d)", out, m.n)
	}
	h := out.Hits[0]
	if h.Path != "projects/invoices.md" || h.Href != p.base+"/page?path=projects%2Finvoices.md" || h.Area != "Projects" {
		t.Errorf("a hit: %+v", h)
	}
	marked := ""
	for _, s := range h.Snippet {
		if s.M {
			marked += s.T
		}
	}
	if marked != "fatture" {
		t.Errorf("the word marked is %q: %+v", marked, h.Snippet)
	}
	if h.Title != "<b>App fatture</b>" || strings.Contains(w.Body.String(), "<script>") {
		t.Errorf("a text was not left as text: %s", w.Body.String())
	}
	if out.Hits[1].Title == "" {
		t.Errorf("a page with no title: %+v", out.Hits[1])
	}
	// a page with no passage still shows what it says, around the word asked for, the word marked
	marked = ""
	for _, s := range out.Hits[1].Snippet {
		if s.M {
			marked += s.T
		}
	}
	if marked != "fatture" || len(out.Hits[1].Snippet) < 2 || strings.HasPrefix(out.Hits[1].Snippet[0].T, "Prima riga") {
		t.Errorf("the body window of a page with no passage: %+v", out.Hits[1].Snippet)
	}
	// a page that says nothing of the word starts at its beginning
	if sn := out.Hits[2].Snippet; len(sn) != 1 || sn[0].M || !strings.HasPrefix(sn[0].T, "nothing about it") {
		t.Errorf("the start of a page: %+v", sn)
	}
}

// the question is counted in characters, as the field's maxlength is: 300 letters with accents are 600 bytes
func TestAskCountsCharactersNotBytes(t *testing.T) {
	r := startCoreIn(t, "italian")
	p := newPage(t, fixtureHub(r))
	p.enter()
	var out struct{ Status string }
	json.Unmarshal(p.get("/ask?q="+url.QueryEscape(strings.Repeat("è", maxQuery))).Body.Bytes(), &out)
	if out.Status != "ready" {
		t.Errorf("300 characters of 2 bytes: %q", out.Status)
	}
	out.Status = ""
	json.Unmarshal(p.get("/ask?q="+url.QueryEscape(strings.Repeat("è", maxQuery+1))).Body.Bytes(), &out)
	if out.Status != "error" {
		t.Errorf("301 characters: %q", out.Status)
	}
	for _, bad := range []string{"a\x00b", "a\x07b", "a\x1bb"} {
		if _, err := r.Search(context.Background(), bad, 5); err == nil {
			t.Errorf("a search with a control character %q went to the core", bad)
		}
	}
}

func TestAskChecksTheQuestionAndOnlyReads(t *testing.T) {
	r := startCore(t)
	rec := &recorder{Caller: r.c}
	r.c = rec
	p := newPage(t, fixtureHub(r))
	p.enter()
	for _, q := range []string{"", "   ", strings.Repeat("x", maxQuery+1)} {
		var out struct{ Status string }
		json.Unmarshal(p.get("/ask?q="+url.QueryEscape(q)).Body.Bytes(), &out)
		if out.Status != "error" {
			t.Errorf("a question of %d characters: %q", len(q), out.Status)
		}
	}
	if len(rec.tools) != 0 {
		t.Errorf("a bad question reached the core: %v", rec.tools)
	}
	p.get("/ask?q=beans")
	p.get("/ask?q=" + url.QueryEscape(`x"}, "op":"write`))
	if len(rec.tools) != 2 {
		t.Fatalf("calls: %v", rec.tools)
	}
	for i, c := range rec.tools {
		if c != "memory_recall" || strings.Contains(rec.args[i], `"op":"write"`) || strings.Contains(rec.args[i], `"mode"`) || !strings.Contains(rec.args[i], `"budget":1200`) {
			t.Errorf("the question made %s %s", c, rec.args[i])
		}
	}
	if w := p.do("POST", p.base+"/ask?q=beans", map[string]string{"Sec-Fetch-Site": "same-origin"}, "x"); w.Code != 405 {
		t.Errorf("a POST to /ask answered %d", w.Code)
	}
}

func TestAskInItalianAndNotReady(t *testing.T) {
	r := startCoreIn(t, "italian")
	p := newPage(t, fixtureHub(r))
	p.enter()
	var out struct {
		Status string
		Hits   []struct{ Area, When string }
	}
	json.Unmarshal(p.get("/ask?q=beans").Body.Bytes(), &out)
	if out.Status != "ready" || len(out.Hits) == 0 || out.Hits[0].Area != "Projects" {
		t.Errorf("%+v", out)
	}
	q := newPage(t, &Hub{state: Connecting, reader: &Reader{}})
	q.enter()
	out.Status = ""
	json.Unmarshal(q.get("/ask?q=beans").Body.Bytes(), &out)
	if out.Status != "connecting" {
		t.Errorf("a question while connecting: %q", out.Status)
	}
}

// a core that does not answer the graph must not hold the first screen: the question is there at once and the Map is
// said to be on its way (the script asks again and the screen is made anew when the Map is ready)
func TestShellHomeDoesNotWaitForASlowGraph(t *testing.T) {
	old := graphWait
	graphWait = 60 * time.Millisecond
	defer func() { graphWait = old }()
	p := mapServer(t, &mapCaller{graph: mapSample, hang: true})
	start := time.Now()
	b := p.get("/").Body.String()
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the first screen waited %v for the graph", d)
	}
	for _, want := range []string{`data-map="slow"`, `id="q"`, `data-k="shell.map.slow"`} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in\n%s", want, b)
		}
	}
	if strings.Contains(b, `id="map"`) {
		t.Errorf("a canvas without a Map")
	}
}

// A passage reads as plain text: no heading marks, no repeated title, no [[link]] syntax, no markdown signs.
func TestCleanPassageIsPlainText(t *testing.T) {
	cases := []struct{ title, in, want string }{
		{"Fattura vecchio", "# Fattura vecchio La Fattura si controlla. Vedi [[finanze/p-102]]", "La Fattura si controlla. Vedi P 102"},
		{"X", "## Note **bold** and `code` and *it* > quote - item", "Note bold and code and it quote item"},
		{"X", "see [[a/b-c|the label]] and [[plain]]", "see the label and Plain"},
		{"X", "a [text](http://example.com) b", "a text b"},
		{"X", "a well-known 2*3 rule", "a well-known 23 rule"},
		{"X", "Vedi [[fatture/fa", "Vedi"}, // a piece cut inside a link leaves no half syntax
	}
	for _, c := range cases {
		if got := cleanPassage(c.in, c.title); got != c.want {
			t.Errorf("cleanPassage(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// The title is taken off the start of a passage by letters: lower-casing K (Kelvin sign) or Ω (Ohm sign) changes the
// byte length, which cut a character in half or panicked.
func TestCleanPassageTitlePrefixIsByLetters(t *testing.T) {
	cases := []struct{ title, in, want string }{
		{"K", "\u212A and more", "and more"},
		{"\u212A", "k and more", "and more"},
		{"\u2126 unit", "\u03C9 unit is here", "is here"},
		{"\u03C9", "\u2126", ""},
		{"Longer title than the text", "\u212A", "\u212A"},
		{"é", "è non è", "è non è"},
	}
	for _, c := range cases {
		if got := cleanPassage(c.in, c.title); got != c.want {
			t.Errorf("cleanPassage(%q, %q) = %q, want %q", c.in, c.title, got, c.want)
		}
	}
}

func TestHighlightMarksWordsNotTheMiddleOfWords(t *testing.T) {
	marked := func(text, q string) []string {
		var out []string
		for _, s := range highlight(text, q) {
			if s.Mark {
				out = append(out, s.Text)
			}
		}
		return out
	}
	cases := []struct {
		text, q string
		want    []string
	}{
		{"he said ai is here", "ai", []string{"ai"}},
		{"he said it", "ai", nil},
		{"the Invoices and invoice", "invoices", []string{"Invoice", "invoice"}},
		{"reinvoice", "invoice", nil},
		{"fatture, Fatture", "fatture", []string{"fatture", "Fatture"}},
		{"àai ai", "ai", []string{"ai"}},
		{"x2ai ai2", "ai", []string{"ai"}},
	}
	for _, c := range cases {
		got := marked(c.text, c.q)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("highlight(%q, %q) marks %q, want %q", c.text, c.q, got, c.want)
		}
	}
}

// The script has each block once: a block written twice registers its listeners twice.
func TestShellScriptHasTheListBlockOnce(t *testing.T) {
	js, err := staticFS.ReadFile("web/shell.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{`$("#ml-filter")`, `$("#ml-close")`, `$("#chip-list")`, `shell.list.none`, `location.hash === "#maplist" &&`} {
		if n := strings.Count(string(js), m); n != 1 {
			t.Errorf("%q appears %d times in shell.js, want once", m, n)
		}
	}
}

func TestMapPreviewIsOneReadAndPlainText(t *testing.T) {
	r := startCore(t)
	rec := &recorder{Caller: r.c}
	r.c = rec
	p := newPage(t, fixtureHub(r))
	p.enter()
	var bad struct{ Status string }
	for _, path := range []string{"", "a\x00b", strings.Repeat("x", maxPath+1)} {
		json.Unmarshal(p.get("/map/preview?path="+url.QueryEscape(path)).Body.Bytes(), &bad)
		if bad.Status != "error" {
			t.Errorf("path %q: %q", path, bad.Status)
		}
	}
	if len(rec.tools) != 0 {
		t.Errorf("a bad path reached the core: %v", rec.tools)
	}
	w := p.get("/map/preview?path=" + url.QueryEscape("projects/garden.md"))
	var out struct {
		Status, Path, Excerpt string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err, w.Body.String())
	}
	if out.Status != "ready" || out.Path != "projects/garden.md" || out.Excerpt == "" || len([]rune(out.Excerpt)) > previewExcerpt+1 {
		t.Fatalf("%+v", out)
	}
	if strings.ContainsAny(out.Excerpt, "#*`[]") || strings.Contains(out.Excerpt, "\n") {
		t.Errorf("markup in the excerpt: %q", out.Excerpt)
	}
	if len(rec.tools) != 1 || rec.tools[0] != "memory_read" {
		t.Errorf("calls: %v", rec.tools)
	}
}

func TestPageExcerptDropsFrontMatter(t *testing.T) {
	front := "---\nkind: concept\norigin: user\nuntil: 2027-01-01\n---\n"
	cases := []struct{ name, body, want string }{
		{"front then text", front + "# Lisbona\n\nDa ricordare: il tram 28.", "Da ricordare: il tram 28."},
		{"front only", front, ""},
		{"front and the title only", front + "# Lisbona\n", ""},
		{"no front", "Un testo semplice.", "Un testo semplice."},
	}
	for _, c := range cases {
		got := pageExcerpt(c.body, "Lisbona")
		if got != c.want {
			t.Errorf("%s: pageExcerpt = %q, want %q", c.name, got, c.want)
		}
		if strings.Contains(got, "kind:") || strings.Contains(got, "origin") {
			t.Errorf("%s: front matter in the excerpt: %q", c.name, got)
		}
	}
}
