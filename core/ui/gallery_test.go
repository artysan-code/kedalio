package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kedalio/protocol"
)

// invented data for the pictures of the look: nobody and nothing real is in it.
const galleryInvoices = `---
origin: https://example.com/fatture
until: 2026-01-31
---
# App fatture

Le fatture si emettono in euro, con IVA al 22%.
Il database è Postgres: SQLite era stato scartato perché due uffici scrivono insieme.

## Regole

- Niente rilasci fino al 20 dicembre.
- Ogni fattura ha un numero progressivo.
- Revisione mensile con [[people/alice]].

## Dove sta

Il codice è nel repository interno. Vedi [[projects/postgres]] per i backup e [[offices/torino]] per chi la usa.

> Se cambia l'aliquota, si avvisa prima la contabilità.
`

// galleryPages is the invented memory the pictures show: an invoicing app for two offices, a vegetable garden, a trip, a few
// people. Each is a page of the list, a day or a few hours old by the invented clock.
func galleryPages(now time.Time) []Found {
	ago := func(d time.Duration) string { return now.Add(-d).UTC().Format(time.RFC3339) }
	h, d := time.Hour, 24*time.Hour
	return []Found{
		{Path: "projects/invoices.md", Title: "Architettura di App fatture", Updated: ago(5 * h)},
		{Path: "casa/orto/calendario.md", Title: "Calendario delle semine", Updated: ago(20 * h)},
		{Path: "viaggi/portogallo/itinerario.md", Title: "Itinerario in Portogallo", Updated: ago(3 * d)},
		{Path: "projects/fatturazione-uffici.md", Title: "Regole di fatturazione tra uffici", Updated: ago(4 * d)},
		{Path: "projects/postgres.md", Title: "Postgres e i backup notturni", Updated: ago(5 * d)},
		{Path: "persone/alice.md", Title: "Alice Ferrari", Updated: ago(6 * d)},
		{Path: "uffici/torino.md", Title: "Ufficio di Torino", Updated: ago(7 * d)},
		{Path: "uffici/bologna.md", Title: "Ufficio di Bologna", Updated: ago(8 * d)},
		{Path: "persone/bob.md", Title: "Bruno Conti", Updated: ago(9 * d)},
		{Path: "casa/orto/fornitori.md", Title: "Contatti dei fornitori dell'orto", Updated: ago(12 * d)},
		{Path: "casa/orto/pomodori.md", Title: "Pomodori: varietà e trapianti", Updated: ago(13 * d)},
		{Path: "casa/manutenzione/caldaia.md", Title: "Manutenzione della caldaia", Updated: ago(15 * d)},
		{Path: "viaggi/portogallo/alloggi.md", Title: "Alloggi a Lisbona e Porto", Updated: ago(17 * d)},
		{Path: "viaggi/portogallo/budget.md", Title: "Budget del viaggio", Updated: ago(18 * d)},
		{Path: "projects/chiusura-del-mese.md", Title: "Procedura di chiusura del mese", Updated: ago(21 * d)},
		{Path: "projects/note-di-credito.md", Title: "Note di credito", Updated: ago(22 * d)},
		{Path: "projects/rilasci.md", Title: "Calendario dei rilasci", Updated: ago(25 * d)},
		{Path: "persone/chiara.md", Title: "Chiara Moretti", Updated: ago(27 * d)},
		{Path: "persone/davide.md", Title: "Davide Greco", Updated: ago(31 * d)},
		{Path: "note/old-plan.md", Title: "Piano vecchio", Updated: ago(40 * d)},
		{Path: "note/idee-per-l-app.md", Title: "Idee per l'app", Updated: ago(44 * d)},
		{Path: "casa/orto/fave.md", Title: "Le fave a 600 metri", Updated: ago(52 * d)},
		{Path: "viaggi/portogallo/ristoranti.md", Title: "Ristoranti da provare", Updated: ago(58 * d)},
		{Path: "projects/fornitori.md", Title: "Fornitori e scadenze", Updated: ago(63 * d)},
		{Path: "readme.md", Title: "Come è organizzata questa memoria", Updated: ago(90 * d)},
	}
}

// galleryDue is what waits to be checked, by the invented clock.
func galleryDue() *Due {
	var d Due
	json.Unmarshal([]byte(`{"expired":[
{"path":"projects/chiusura-del-mese.md","title":"Procedura di chiusura del mese","until":"2026-11-30"},
{"path":"projects/rilasci.md","title":"Calendario dei rilasci","until":"2026-12-10"},
{"path":"casa/manutenzione/caldaia.md","title":"Manutenzione della caldaia","until":"2026-12-12"}],
"to_check":[
{"path":"casa/orto/fornitori.md","title":"Contatti dei fornitori dell'orto"},
{"path":"offices/torino.md","title":"Ufficio di Torino","checked":"2026-09-02","days":105},
{"path":"people/alice.md","title":"Alice Ferrari","checked":"2026-10-20","days":57},
{"path":"viaggi/portogallo/budget.md","title":"Budget del viaggio","checked":"2026-11-25","days":21}]}`), &d)
	return &d
}

// galleryGraph gives each invented page a number of links, as the map of the memory will say it.
func galleryGraph(now time.Time) *GraphData {
	g := &GraphData{}
	for i, f := range galleryPages(now) {
		g.Nodes = append(g.Nodes, GNode{Path: f.Path, Title: f.Title, Degree: (i*7+3)%9 + 1})
	}
	g.Nodes[0].Degree, g.Nodes[4].Degree = 14, 11
	g.Total = len(g.Nodes)
	return g
}

// galleryCaller answers the pages that need a cast (several writers, a log with several clients) with invented data and
// leaves the rest to the real core.
type galleryCaller struct {
	Caller
	now time.Time
}

func (g galleryCaller) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	switch a := args.(type) {
	case protocol.MemoryRead:
		if a.Path == "projects/invoices.md" && a.Authors {
			lines := strings.Count(galleryInvoices, "\n") + 1
			a1, a2 := lines*5/10, lines*3/10
			return json.Marshal(map[string]any{"path": a.Path, "rev": 4, "revisions_compared": 4, "authors": []Run{
				{Text: "---", Lines: a1, By: "owner", Day: "2026-11-12", Rev: 1},
				{Text: "Regole", Lines: a2, By: "oauth:Claude Code", Day: "2026-12-02", Rev: 3},
				{Text: "Dove sta", Lines: lines - a1 - a2, By: "oauth:ChatGPT", Day: "2026-12-14", Rev: 4}}})
		}
		if a.Path == "projects/invoices.md" {
			raw, err := g.Caller.Call(ctx, tool, args)
			if err != nil {
				return nil, err
			}
			var m map[string]any
			json.Unmarshal(raw, &m)
			m["links"] = map[string]any{
				"out":     []any{map[string]any{"path": "projects/postgres.md", "rel": "usa"}, map[string]any{"path": "people/alice.md", "rel": "revisore"}, "offices/torino.md", map[string]any{"target": "Contabilità", "missing": true}},
				"back":    []string{"notes/old-plan.md", "projects/rilasci.md"},
				"related": []any{map[string]any{"from": "projects/fornitori.md", "rel": "stesso cliente"}},
			}
			return json.Marshal(m)
		}
	case protocol.MemoryRecall:
		if a.Mode == "search" && strings.Contains(strings.ToLower(a.Query), "fattur") {
			day := func(n int) string { return g.now.Add(-time.Duration(n) * 24 * time.Hour).UTC().Format(time.RFC3339) }
			return json.Marshal(map[string]any{"results": []Found{
				{Path: "projects/invoices.md", Title: "Architettura di App fatture", Updated: day(0), Excerpt: "Le fatture si emettono in euro, con IVA al 22%. Il database è Postgres: due uffici scrivono insieme."},
				{Path: "projects/fatturazione-uffici.md", Title: "Regole di fatturazione tra uffici", Updated: day(4), Excerpt: "Quando un ufficio compra dall'altro, la fattura nasce nel primo e arriva al secondo già controllata."},
				{Path: "projects/note-di-credito.md", Title: "Note di credito", Updated: day(22), Excerpt: "Una nota di credito non cancella la fattura: la compensa, e resta scritta accanto."},
				{Path: "projects/chiusura-del-mese.md", Title: "Procedura di chiusura del mese", Updated: day(21), Excerpt: "Ogni ufficio controlla le fatture emesse e quelle ricevute prima del giorno cinque."},
				{Path: "offices/torino.md", Title: "Ufficio di Torino", Updated: day(7), Excerpt: "Due persone, usano l'app fatture ogni giorno."}}})
		}
	case protocol.MemoryList:
		if a.What == "" && a.Folder == "" {
			all := galleryPages(g.now)
			return json.Marshal(map[string]any{"documents": all[:min(len(all), max(a.Limit, 1))]})
		}
		if a.What == "due" {
			return json.Marshal(galleryDue())
		}
		if a.What == "unanswered" {
			return json.Marshal(map[string]any{"unanswered": []Unanswered{
				{Question: "Qual è il fuso orario per le scadenze dell'ufficio di Torino?", Count: 3, LastDay: "2026-12-16"},
				{Question: "Chi approva le note di credito sopra i 5.000 €?", Count: 2, LastDay: "2026-12-15"},
				{Question: "Quando fioriscono le fave a 600 metri?", Count: 1, LastDay: "2026-12-12"}}})
		}
		if a.What == "activity" {
			ago := func(d time.Duration) string { return g.now.Add(-d).UTC().Format(time.RFC3339) }
			rows := []Activity{
				{At: ago(20 * time.Second), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"projects/invoices.md"}, Outcome: "ok", MS: 4},
				{At: ago(2 * time.Minute), By: "oauth:ChatGPT", Tool: "memory_recall", Op: "search", Outcome: "nothing", MS: 31},
				{At: ago(9 * time.Minute), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"projects/postgres.md"}, Outcome: "ok", MS: 3},
				{At: ago(9*time.Minute + 20*time.Second), By: "oauth:Claude Code", Tool: "memory_read", Paths: []string{"projects/postgres.md"}, Outcome: "ok", MS: 3},
				{At: ago(11 * time.Minute), By: "oauth:Claude Code", Tool: "memory_write", Op: "edit", Paths: []string{"projects/invoices.md"}, Outcome: "ok", MS: 12},
				{At: ago(40 * time.Minute), By: "oauth:ChatGPT", Tool: "memory_write", Op: "write", Paths: []string{"people/bob.md"}, Outcome: "refused", MS: 2},
				{At: ago(3 * time.Hour), By: "owner", Tool: "tasks_list", Outcome: "ok", MS: 6},
				{At: ago(26 * time.Hour), By: "upkeep", Tool: "memory_upkeep", Outcome: "ok", MS: 900},
				{At: ago(27 * time.Hour), By: "oauth:Claude Code", Tool: "session_start", Outcome: "ok", MS: 40},
			}
			return json.Marshal(map[string]any{"activity": rows})
		}
	}
	return g.Caller.Call(ctx, tool, args)
}

// TestGallery writes every screen in every state as a file, for the pictures of the look (docs/ui-states.md). It runs
// only when KEDALIO_UI_GALLERY names an empty folder (KEDALIO_UI_GALLERY_LANG: it or en); the files point at the page's
// own static files by path, so a browser opens them straight from disk. The data is invented.
func TestGallery(t *testing.T) {
	out := os.Getenv("KEDALIO_UI_GALLERY")
	if out == "" {
		t.Skip("set KEDALIO_UI_GALLERY to a folder to write the gallery")
	}
	lang := os.Getenv("KEDALIO_UI_GALLERY_LANG")
	if lang == "" {
		lang = "it"
	}
	time.Local = time.UTC
	gnow := time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC)
	web, _ := filepath.Abs("web")
	full := map[string]string{"it": "italian", "en": "english"}[lang]
	r := startCoreIn(t, full)
	ctx := context.Background()
	write := func(path, body string) {
		t.Helper()
		zero := 0
		if _, err := r.c.Call(ctx, "memory_write", map[string]any{"op": "write", "path": path, "base_rev": &zero, "body": body}); err != nil {
			t.Fatal(err)
		}
	}
	write("projects/invoices.md", galleryInvoices)
	write("projects/postgres.md", "# Postgres\n\nUsato dall'app fatture. Backup ogni notte alle 02:00.\n")
	write("people/alice.md", "# Alice\n\nRivede le fatture ogni mese. Preferisce un riassunto breve.\n")
	write("offices/torino.md", "# Ufficio di Torino\n\nDue persone, usano l'app fatture ogni giorno.\n")
	write("notes/old-plan.md", "---\norigin: https://example.com/piano\n---\n# Piano vecchio\n\nIl primo piano delle fatture, tenuto per riferimento.\n")
	for range 2 {
		r.Search(ctx, "chi cura la base lunare", 5)
	}
	r.Search(ctx, "una domanda senza risposta", 5)
	r.Search(ctx, "fatture", 5)
	cast := &Reader{c: galleryCaller{r.c, gnow}, Caps: r.Caps, Lang: r.Lang}

	type shot struct {
		name, path string
		hub        *Hub
	}
	ready := func(rd *Reader) *Hub { return fixtureHub(rd) }
	old := &Reader{c: r.c, Lang: r.Lang}
	needFull := &Reader{c: failing{r.c, "memory_list", refusalOf(`{"errors":[{"field":"what","problem":"activity is the owner's reading, not for this client","fix":"x"}]}`)}, Caps: r.Caps, Lang: r.Lang}
	slow := &Reader{c: failing{r.c, "memory_read", context.DeadlineExceeded}, Caps: r.Caps, Lang: r.Lang}
	broken := &Reader{c: failing{r.c, "memory_read", errors.New("la risposta del server non è quella che la pagina si aspetta")}, Caps: r.Caps, Lang: r.Lang}
	hub := func(st State, err error) *Hub {
		h := &Hub{state: st, err: err, code: "7K3F", authURL: "https://kedalio.example.com/oauth/authorize?state=x", remote: true}
		h.reader = &Reader{Lang: r.Lang}
		return h
	}
	inv := "/page?path=" + url.QueryEscape("projects/invoices.md")
	// the map's reading is G's; here a stand-in answers it, as a core that has it will
	graphErr := map[*Reader]error{needFull: ErrNeedsFull, old: ErrTooOld}
	oldGraph := readGraph
	defer func() { readGraph = oldGraph }()
	readGraph = func(ctx context.Context, s *Server, rd *Reader, folder string) (*GraphData, error) {
		if err := graphErr[rd]; err != nil {
			return nil, err
		}
		return galleryGraph(gnow), nil
	}
	noGraph := &Reader{c: cast.c, Caps: r.Caps, Lang: r.Lang}
	graphErr[noGraph] = ErrNeedsFull
	oldCast := &Reader{c: cast.c, Lang: r.Lang}
	graphErr[oldCast] = ErrTooOld
	slowList := &Reader{c: failing{r.c, "memory_list", context.DeadlineExceeded}, Caps: r.Caps, Lang: r.Lang}
	brokenList := &Reader{c: failing{r.c, "memory_list", errors.New("la risposta del server non è quella che la pagina si aspetta")}, Caps: r.Caps, Lang: r.Lang}
	emptyMemory := &Reader{c: emptyList{r.c}, Caps: r.Caps, Lang: r.Lang}
	shots := []shot{
		{"home", "/", ready(cast)},
		{"map", "/map", ready(cast)},
		{"home-no-graph", "/", ready(noGraph)},
		{"home-too-old", "/", ready(oldCast)},
		{"home-empty", "/", ready(emptyMemory)},
		{"pages", "/pages", ready(cast)},
		{"pages-no-graph", "/pages", ready(noGraph)},
		{"pages-too-old", "/pages", ready(oldCast)},
		{"pages-empty", "/pages", ready(emptyMemory)},
		{"pages-slow", "/pages", ready(slowList)},
		{"pages-error", "/pages", ready(brokenList)},
		{"search", "/search?q=fatture", ready(cast)},
		{"search-empty", "/search?q=attraversamento+zebrato", ready(cast)},
		{"search-none", "/search", ready(cast)},
		{"page", inv, ready(cast)},
		{"page-missing", "/page?path=" + url.QueryEscape("projects/nope.md"), ready(cast)},
		{"neighbors", "/neighbors?path=" + url.QueryEscape("projects/invoices.md"), ready(cast)},
		{"neighbors-empty", "/neighbors?path=" + url.QueryEscape("offices/torino.md"), ready(cast)},
		{"due", "/due", ready(cast)},
		{"unanswered", "/unanswered", ready(cast)},
		{"activity", "/activity", ready(cast)},
		{"due-too-old", "/due", ready(old)},
		{"page-authors-too-old", inv, ready(old)},
		{"activity-needs-full", "/activity", ready(needFull)},
		{"page-slow", inv, ready(slow)},
		{"page-error", inv, ready(broken)},
		{"connecting", "/", hub(Connecting, nil)},
		{"signing-in", "/", hub(SigningIn, nil)},
		{"needs-sign-in", "/", hub(NeedsSignIn, ErrSignIn)},
		{"failed", "/", hub(Failed, errors.New("reach the server: dial tcp: connection refused"))},
	}
	for _, s := range shots {
		p := newPage(t, s.hub)
		p.Server.now = func() time.Time { return gnow }
		p.Server.lang = lang
		p.enter()
		body := p.get(s.path).Body.String()
		body = strings.ReplaceAll(body, p.base+"/static/", "file://"+web+"/")
		if err := os.WriteFile(filepath.Join(out, s.name+".html"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// failing makes one tool answer with an error and leaves the others to the real core.
type failing struct {
	Caller
	tool string
	err  error
}

func (f failing) Call(ctx context.Context, tool string, args any) (json.RawMessage, error) {
	if tool == f.tool {
		return nil, f.err
	}
	return f.Caller.Call(ctx, tool, args)
}
