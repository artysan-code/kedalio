package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"kedalio/core/mcp"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
)

const browseUsage = "usage: kedalio-core browse [-data dir] [-width n] [-height n] [-no-color]"

// errBrowseDocument is what opening a hit that is a document of a collection says: the browser reads the wiki pages, and
// a document has no page body in the store to show.
var errBrowseDocument = errors.New("documents of collections are not browsable here; read them through the connector")

// storeSource is browseSource over the memory of one database. It only reads; the model never reaches a write.
type storeSource struct {
	ctx context.Context
	s   *memory.Store
	ix  *search.Index
}

func (b storeSource) List(prefix string, limit int) ([]browseItem, error) {
	infos, err := b.s.List(b.ctx, prefix, memory.ListOpts{Limit: limit})
	if err != nil {
		return nil, err
	}
	items := make([]browseItem, 0, len(infos))
	for _, i := range infos {
		items = append(items, browseItem{Path: cleanLine(i.Path), Title: cleanLine(i.Title)})
	}
	return items, nil
}

func (b storeSource) Search(query string, limit int) ([]browseItem, error) {
	// No embedder: the browser must not call a model server, so it searches by words alone.
	ans, err := b.ix.Search(b.ctx, query, search.Options{Limit: limit})
	if err != nil {
		return nil, err
	}
	items := make([]browseItem, 0, len(ans.Results))
	for _, r := range ans.Results {
		title := cleanLine(r.Title)
		if strings.HasPrefix(r.Path, "doc:") {
			title = "[document] " + title
		}
		items = append(items, browseItem{Path: cleanLine(r.Path), Title: title})
	}
	return items, nil
}

func (b storeSource) Page(path string) (browsePage, error) {
	if strings.HasPrefix(path, "doc:") {
		return browsePage{}, errBrowseDocument
	}
	d, err := b.s.Get(b.ctx, path)
	if err != nil {
		return browsePage{}, err
	}
	if d == nil {
		return browsePage{}, fmt.Errorf("no page %q", path)
	}
	return browsePage{Title: cleanLine(d.Title), Body: d.Body}, nil // the renderer cleans the body, nil
}

func (b storeSource) Links(path string) (browseLinks, error) {
	l, err := b.s.Links(b.ctx, path, nil)
	if err != nil {
		return browseLinks{}, err
	}
	var out browseLinks
	for _, p := range l.Back {
		out.Back = append(out.Back, cleanLine(p))
	}
	for _, o := range l.Out {
		out.Out = append(out.Out, browseLink{Target: cleanLine(o.Target), Path: cleanLine(o.Path), Rel: cleanLine(o.Rel)})
	}
	for _, r := range l.Related {
		out.Related = append(out.Related, browseRelated{From: cleanLine(r.From), Rel: cleanLine(r.Rel)})
	}
	return out, nil
}

func (b storeSource) Stats() (browseStats, error) {
	st, err := b.s.Stats(b.ctx, b.ix, memory.StatsLimits{})
	if err != nil {
		return browseStats{}, err
	}
	out := browseStats{Pages: st.Pages, Words: st.Words, Tasks: st.Tasks, DatabaseBytes: st.DatabaseBytes}
	for _, a := range st.Areas {
		out.Areas = append(out.Areas, browseArea{Area: cleanLine(a.Area), Pages: a.Pages, Words: a.Words})
	}
	for _, l := range st.Largest {
		out.Largest = append(out.Largest, browseItem{Path: cleanLine(l.Path), Title: strconv.Itoa(l.Words) + " words"})
	}
	return out, nil
}

func (b storeSource) Audit() ([]browseFinding, error) {
	found, err := b.s.Audit(b.ctx, memory.AuditOpts{Owner: "owner", MaxWords: mcp.MaxWords(b.s.Areas), Index: b.ix})
	if err != nil {
		return nil, err
	}
	out := make([]browseFinding, 0, len(found))
	for _, f := range found {
		paths := make([]string, 0, len(f.Paths))
		for _, p := range f.Paths {
			paths = append(paths, cleanLine(p))
		}
		out = append(out, browseFinding{Name: f.Name, Count: f.Count, Paths: paths, More: f.More})
	}
	return out, nil
}

// terminalSize is the width and height the screen is drawn for: the flags, else COLUMNS and LINES, else 80 by 24 (the
// standard library cannot ask the terminal).
func terminalSize(width, height int) (int, int) {
	pick := func(flagged int, name string, def int) int {
		if flagged > 0 {
			return flagged
		}
		if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
			return n
		}
		return def
	}
	return pick(width, "COLUMNS", 80), pick(height, "LINES", 24)
}

// isTerminal says whether w is a character device, so colour goes to a person and never into a pipe or a file.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// runBrowse is `kedalio-core browse [-data dir] [-width n] [-height n] [-no-color]`: a terminal browser over the memory,
// one command per input line. It opens the database like `stats` (migrating after an upgrade, safe while the core runs)
// and writes nothing; it ends on `q` or at the end of stdin.
func runBrowse(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("browse", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	width := fs.Int("width", 0, "columns (default $COLUMNS, else 80)")
	height := fs.Int("height", 0, "lines per screen (default $LINES, else 24)")
	noColor := fs.Bool("no-color", false, "no colour")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		if err == nil {
			err = fmt.Errorf("unexpected argument %q", fs.Arg(0))
		}
		return fmt.Errorf("%v; %s", err, browseUsage)
	}
	d, s, ix, err := openMemory(ctx, *data)
	if err != nil {
		return err
	}
	defer d.Close()
	w, h := terminalSize(*width, *height)
	_, noColorEnv := os.LookupEnv("NO_COLOR")
	m := &browseModel{
		Src:    storeSource{ctx: ctx, s: s, ix: ix},
		Render: renderMarkdown,
		Width:  w,
		Height: h,
		Color:  !*noColor && !noColorEnv && isTerminal(stdout),
	}
	print := func(lines []string) {
		for _, l := range lines {
			fmt.Fprintln(stdout, l)
		}
	}
	print(m.Start())
	sc := bufio.NewScanner(stdin)
	// A pasted line may be long; the default 64 KB cap would end the session with an error.
	sc.Buffer(nil, 1<<20)
	for {
		fmt.Fprint(stdout, "> ")
		if !sc.Scan() {
			fmt.Fprintln(stdout)
			return sc.Err()
		}
		out, quit := m.Update(sc.Text())
		print(out)
		if quit {
			return nil
		}
	}
}
