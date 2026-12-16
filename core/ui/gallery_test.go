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
	case protocol.MemoryList:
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
	shots := []shot{
		{"home", "/", ready(cast)},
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
