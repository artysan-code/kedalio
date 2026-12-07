package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"kedalio/core/mcp"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
)

const (
	statsUsage = "usage: kedalio-core stats [-data dir] [-json]"
	auditUsage = "usage: kedalio-core audit [-data dir] [-cap n] [-json]"
)

// openMemory is the memory of the database in dir, for a command that reads it: migrated like the core would (an upgrade's first command may do it), with
// the areas of its language (the folders the diary and the inbox live in).
func openMemory(ctx context.Context, dir string) (*sql.DB, *memory.Store, *search.Index, error) {
	d, err := openData(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := memory.Migrate(ctx, d); err != nil {
		d.Close()
		return nil, nil, nil, err
	}
	ix, err := search.New(ctx, d)
	if err != nil {
		d.Close()
		return nil, nil, nil, err
	}
	var language string
	if err := d.QueryRowContext(ctx, "select v from memory_meta where k = 'language'").Scan(&language); err != nil && !errors.Is(err, sql.ErrNoRows) {
		d.Close()
		return nil, nil, nil, err
	}
	s := memory.New(d, ix)
	s.Areas = memory.AreasEN
	if language == "Italian" {
		s.Areas = memory.AreasIT
	}
	return d, s, ix, nil
}

// runStats is `kedalio-core stats [-data dir] [-json]`: the memory in numbers (pages and words per area and kind, the
// database's size, the longest pages, the growth of the last weeks). It opens the database and migrates it like the core, writes no page, does not start the core, and may
// run while the core runs. Numbers and paths only, never a page's text.
func runStats(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return fmt.Errorf("%v; %s", err, statsUsage)
	}
	d, s, ix, err := openMemory(ctx, *data)
	if err != nil {
		return err
	}
	defer d.Close()
	st, err := s.Stats(ctx, ix, memory.StatsLimits{})
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out, st)
	}
	fmt.Fprintf(out, "pages: %d, words: %d, tasks: %d\n", st.Pages, st.Words, st.Tasks)
	fmt.Fprintf(out, "collections: %d, documents: %d\n", st.Collections, st.Documents)
	fmt.Fprintf(out, "database: %.1f MB\n", float64(st.DatabaseBytes)/(1<<20))
	fmt.Fprintln(out, "areas:")
	for _, a := range st.Areas {
		fmt.Fprintf(out, "  %-14s %5d pages %8d words   %s\n", a.Area, a.Pages, a.Words, counts(a.Kinds))
	}
	fmt.Fprintf(out, "kinds: %s\n", counts(st.Kinds))
	fmt.Fprintln(out, "largest pages:")
	for _, p := range st.Largest {
		fmt.Fprintf(out, "  %6d words  %s\n", p.Words, p.Path)
	}
	fmt.Fprintln(out, "growth (weeks starting on Monday):")
	for _, w := range st.Weeks {
		fmt.Fprintf(out, "  %s  %4d new pages  %5d revisions\n", w.Week, w.Pages, w.Revisions)
	}
	return nil
}

// runAudit is `kedalio-core audit [-data dir] [-cap n] [-json]`: the deterministic audits (orphans, broken links, pages
// too long or with no opening sentence or last written by someone else than the owner, empty collections, documents no
// page cites, links that name a page one or two edits away), each with how many it found and the first -cap paths.
// It writes no page (it migrates the database like the core) and prints paths, never a page's text.
func runAudit(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	limit := fs.Int("cap", 20, "paths listed per audit")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return fmt.Errorf("%v; %s", err, auditUsage)
	}
	if *limit < 1 {
		return fmt.Errorf("-cap is a number from 1; %s", auditUsage)
	}
	d, s, ix, err := openMemory(ctx, *data)
	if err != nil {
		return err
	}
	defer d.Close()
	found, err := s.Audit(ctx, memory.AuditOpts{Owner: "owner", MaxWords: mcp.MaxWords(s.Areas), Cap: *limit, Index: ix})
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out, found)
	}
	total := 0
	for _, f := range found {
		fmt.Fprintf(out, "%s: %d\n", f.Name, f.Count)
		for _, p := range f.Paths {
			fmt.Fprintf(out, "  %s\n", p)
		}
		if f.More {
			fmt.Fprintf(out, "  ... and %d more (-cap lists more)\n", f.Count-len(f.Paths))
		}
		total += f.Count
	}
	fmt.Fprintf(out, "total: %d findings\n", total)
	return nil
}

func printJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// counts is a map's «key n» pairs, the biggest first.
func counts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s %d", k, m[k])
	}
	return strings.Join(parts, ", ")
}
