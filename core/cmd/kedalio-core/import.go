package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"kedalio/core/mcp"
	"kedalio/core/memory"
	"kedalio/core/memory/search"
	"kedalio/core/mirror"
	"kedalio/core/projects"
	"kedalio/core/tasks"
	"kedalio/core/vault"
)

const importUsage = "usage: kedalio-core import [-data dir] <folder>"

// errImportIncomplete ends an import that left something out: its report is already printed, and the exit code says
// the database is not the copy.
var errImportIncomplete = errors.New("import finished with pages or project entries left out (listed above): nothing was replaced")

// runImport is `kedalio-core import [-data dir] <folder>`, the inverse of export: the folder of a plain-text copy goes
// into the database of -data. The folder is checked against its manifest first (a changed, missing, extra or unknown
// format file refuses the whole import); the database takes the manifest's language; every page then goes through the
// rules memory_write applies (mcp.ImportPage), and when any page is refused nothing is written; a page that holds what
// looks like a secret is left out and listed instead, and the rest goes in. A page that is there
// with other text is left as it is and listed, and the command ends with an error: there is no overwrite. The core
// must not be running on the data: the import holds the database exclusively, so a running core is refused. The
// instance must have started once (it needs its key file); the pages' own timestamps are not in an export, so a page
// is dated by the import, while ids (task ids are in the page paths and text) are as exported.
func runImport(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w; %s", err, importUsage)
	}
	if fs.NArg() != 1 {
		return errors.New(importUsage)
	}
	dir := fs.Arg(0)
	// before the database is touched: a copy that was changed or is of a newer format stops here
	manifest, _, _, err := mirror.ReadFolder(dir)
	if err != nil {
		return err
	}

	d, err := openData(*data)
	if err != nil {
		return err
	}
	defer d.Close()
	// one connection in exclusive locking mode: while it holds the database a running core cannot write, and a core
	// already running holds the shared memory of the WAL, so taking it fails
	d.SetMaxOpenConns(1)
	if _, err := d.ExecContext(ctx, "pragma locking_mode = exclusive"); err != nil {
		return err
	}
	if _, err := d.ExecContext(ctx, "begin exclusive; commit"); err != nil {
		return fmt.Errorf("the core seems to be running on %s (or another command has the database): stop it and import again: %w", *data, err)
	}
	if err := memory.Migrate(ctx, d); err != nil {
		return err
	}
	if err := vault.Migrate(ctx, d); err != nil {
		return err
	}
	if err := tasks.Migrate(ctx, d); err != nil {
		return err
	}
	if err := projects.Migrate(ctx, d); err != nil {
		return err
	}
	index, err := search.New(ctx, d)
	if err != nil {
		return err
	}
	store := memory.New(d, index)
	language, seeded, switching, err := planImportLanguage(ctx, d, manifest.Language)
	if err != nil {
		return err
	}
	var zone string
	if err := d.QueryRowContext(ctx, "select v from memory_meta where k = 'zone'").Scan(&zone); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	loc, err := tasks.LoadZone(zone)
	if err != nil {
		return err
	}
	store.Areas = memory.LanguageNamed(language).Areas
	book := tasks.NewBook(store, d, "owner", loc, "owner")
	v, err := vault.Open(ctx, d, *data)
	if err != nil {
		return err
	}
	var tok [32]byte
	if _, err := rand.Read(tok[:]); err != nil {
		return err
	}
	srv, err := mcp.New(mcp.Config{Memory: store, Search: index, Tasks: book, Mask: v.Mask,
		Token: hex.EncodeToString(tok[:]), Language: language, Zone: loc})
	if err != nil {
		return err
	}
	sink := mirror.Sink{
		Check: func(ctx context.Context, page, body string) (mirror.State, []string, error) {
			for _, w := range mcp.ImportWarnings(page, body) {
				fmt.Fprintf(out, "warning %s: %s\n", page, w)
			}
			// a seeded view is removed when the language is switched, so the export's page of that path is new
			if slices.Contains(seeded, page) {
				r, err := srv.ImportJudge(ctx, page, body)
				return mirror.New, r, err
			}
			st, r, err := srv.ImportCheck(ctx, page, body)
			return mirror.State(st), r, err
		},
		Secrets:       srv.ImportSecrets,
		CheckProjects: srv.ImportCheckProjects,
		// the language is switched only when everything has been checked: a refused import leaves the database as it was
		Prepare: func(ctx context.Context) error {
			if !switching {
				return nil
			}
			return applyImportLanguage(ctx, d, store, language, seeded)
		},
		Stamp: store.SetStamps,
		Write: func(ctx context.Context, page, body string) (mirror.State, []string, error) {
			st, r, err := srv.ImportPage(ctx, page, body)
			return mirror.State(st), r, err
		},
	}
	rep, err := mirror.Import(ctx, d, dir, sink, time.Now())
	if err != nil {
		return err
	}
	if len(rep.Refused) > 0 {
		paths := make([]string, 0, len(rep.Refused))
		for p := range rep.Refused {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			fmt.Fprintf(out, "refused %s: %s\n", p, strings.Join(rep.Refused[p], "; "))
		}
		return fmt.Errorf("%d pages refused by the memory's rules: nothing was imported", len(paths))
	}
	for _, s := range rep.Skipped {
		fmt.Fprintf(out, "skipped %s\n", s)
	}
	leftOut := ""
	if len(rep.LeftOut) > 0 {
		leftOut = fmt.Sprintf(", %d left out", len(rep.LeftOut))
		fmt.Fprintf(out, "Left out because they hold what looks like a secret, which Kedalio never keeps (%d; the secret is not shown). Take it out of the page in your memory and export again, or write the page again without it:\n", len(rep.LeftOut))
		for _, s := range rep.LeftOut {
			fmt.Fprintf(out, "left out %s\n", s)
		}
	}
	fmt.Fprintf(out, "imported %d pages and %d project entries from %s (%d pages were there already, %d skipped%s)\n",
		len(rep.Written), rep.Projects, dir, len(rep.Same), len(rep.Skipped), leftOut)
	if !rep.Clean() {
		return errImportIncomplete
	}
	return nil
}

// planImportLanguage decides the database's language for an import, which is the export's (the area names of its pages
// are in it), and which view pages an earlier version seeded the switch removes, without changing anything. A database that holds only what
// the first start of an earlier version wrote (its view pages, by «kedalio» and never edited) can be switched: those views are removed so
// that the export's own, in its language, take their place. One that holds other pages keeps its language, and an
// export of another one is refused. An export that names no language leaves it as it is. applyImportLanguage does it.
func planImportLanguage(ctx context.Context, d *sql.DB, want string) (language string, seeded []string, switching bool, err error) {
	var have string
	if err := d.QueryRowContext(ctx, "select v from memory_meta where k = 'language'").Scan(&have); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", nil, false, err
	}
	if want == "" || want == have {
		return have, nil, false, nil
	}
	var others int
	if err := d.QueryRowContext(ctx, "select count(*) from docs where deleted = 0 and not (path like 'views/%' and by = 'kedalio' and rev = 1)").Scan(&others); err != nil {
		return "", nil, false, err
	}
	if others > 0 {
		return "", nil, false, fmt.Errorf("the export is in %s and this database in %s, which already holds pages: import into a new instance (or one started with -language %s)", want, have, want)
	}
	rows, err := d.QueryContext(ctx, "select path from docs where deleted = 0 and path like 'views/%'")
	if err != nil {
		return "", nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return "", nil, false, err
		}
		seeded = append(seeded, p)
	}
	return want, seeded, true, rows.Err()
}

// applyImportLanguage switches the database to the language planImportLanguage chose and removes the seeded views.
func applyImportLanguage(ctx context.Context, d *sql.DB, store *memory.Store, language string, seeded []string) error {
	// removed as a revision, so the search index and the links follow; the export's page of the same path revives it
	for _, p := range seeded {
		if err := store.Remove(ctx, p, "kedalio"); err != nil {
			return err
		}
	}
	_, err := d.ExecContext(ctx, "insert into memory_meta (k, v) values ('language', ?) on conflict (k) do update set v = excluded.v", language)
	return err
}
