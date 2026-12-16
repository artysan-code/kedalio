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
)

// TestGallery writes every screen in every state as a file, for the pictures of the look (docs/ui-states.md). It runs
// only when KEDALIO_UI_GALLERY names an empty folder; the files point at the page's own static files by path, so a
// browser opens them straight from disk. The data is invented.
func TestGallery(t *testing.T) {
	out := os.Getenv("KEDALIO_UI_GALLERY")
	if out == "" {
		t.Skip("set KEDALIO_UI_GALLERY to a folder to write the gallery")
	}
	web, _ := filepath.Abs("web")
	r := startCore(t)
	ctx := context.Background()
	write := func(path, body string) {
		t.Helper()
		zero := 0
		if _, err := r.c.Call(ctx, "memory_write", map[string]any{"op": "write", "path": path, "base_rev": &zero, "body": body}); err != nil {
			t.Fatal(err)
		}
	}
	write("projects/invoices.md", "---\norigin: https://example.com/invoices\nuntil: 2026-01-31\n---\n# Invoice app\n\nInvoices are issued in euros, with VAT at 22%.\nThe database is Postgres: SQLite was dropped because two offices write together. See [[projects/postgres]] and [[people/alice]].\nNo releases until 20 December.\n")
	write("projects/postgres.md", "# Postgres\n\nUsed by the invoice app. Backups every night at 02:00.\n")
	write("people/alice.md", "# Alice\n\nReviews the invoices each month. Prefers a short summary.\n")
	write("notes/old-plan.md", "---\norigin: https://example.com/plan\n---\n# Old plan\n\nThe first plan for invoices, kept for reference.\n")
	for range 2 {
		r.Search(ctx, "who maintains the moon base", 5)
	}
	r.Search(ctx, "invoices", 5)

	type shot struct {
		name, path string
		hub        *Hub
		reader     *Reader
	}
	ready := func(rd *Reader) *Hub { return fixtureHub(rd) }
	old := &Reader{c: r.c}
	full := &Reader{c: failing{r.c, "memory_list", refusalOf(`{"errors":[{"field":"what","problem":"activity is the owner's reading, not for this client","fix":"x"}]}`)}, Caps: r.Caps}
	slow := &Reader{c: failing{r.c, "memory_read", context.DeadlineExceeded}, Caps: r.Caps}
	broken := &Reader{c: failing{r.c, "memory_read", errors.New("the core answered with something this page does not know")}, Caps: r.Caps}
	hub := func(st State, err error) *Hub {
		return &Hub{state: st, err: err, code: "7K3F", authURL: "https://kedalio.example.com/oauth/authorize?state=x", remote: true}
	}
	shots := []shot{
		{"home", "/", ready(r), r},
		{"search", "/search?q=invoices", ready(r), r},
		{"search-empty", "/search?q=zebra+crossing", ready(r), r},
		{"search-none", "/search", ready(r), r},
		{"page", "/page?path=" + url.QueryEscape("projects/invoices.md"), ready(r), r},
		{"page-missing", "/page?path=" + url.QueryEscape("projects/nope.md"), ready(r), r},
		{"neighbors", "/neighbors?path=" + url.QueryEscape("projects/invoices.md"), ready(r), r},
		{"neighbors-empty", "/neighbors?path=" + url.QueryEscape("notes/old-plan.md"), ready(r), r},
		{"due", "/due", ready(r), r},
		{"unanswered", "/unanswered", ready(r), r},
		{"activity", "/activity", ready(r), r},
		{"due-too-old", "/due", ready(old), old},
		{"page-authors-too-old", "/page?path=" + url.QueryEscape("projects/invoices.md"), ready(old), old},
		{"activity-needs-full", "/activity", ready(full), full},
		{"page-slow", "/page?path=" + url.QueryEscape("projects/invoices.md"), ready(slow), slow},
		{"page-error", "/page?path=" + url.QueryEscape("projects/invoices.md"), ready(broken), broken},
		{"connecting", "/", hub(Connecting, nil), nil},
		{"signing-in", "/", hub(SigningIn, nil), nil},
		{"needs-sign-in", "/", hub(NeedsSignIn, ErrSignIn), nil},
		{"failed", "/", hub(Failed, errors.New("reach the server: dial tcp: connection refused")), nil},
	}
	for _, s := range shots {
		p := newPage(t, s.hub)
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
