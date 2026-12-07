package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"kedalio/core/memory"
	"kedalio/core/mirror"
	"kedalio/core/projects"
)

const exportUsage = "usage: kedalio-core export [-data dir] -out <folder>"

// runExport is `kedalio-core export [-data dir] -out <folder>`: every page as a Markdown file, projects.json and a
// manifest with a sha256 per file, in a new or empty folder (mirror.Export). It opens the data as the other offline
// commands do and, like them, does not refuse while the core runs: the database is WAL and the export is one read
// transaction, so it sees one moment and takes no lock a writer waits on. The copy is plain text of what the owner
// wrote, so the folder is 0700 and the files 0600; it is not a restore source (the encrypted backups are).
func runExport(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", env("DATA", "data"), "folder of the database (core.db) and the instance key (kek)")
	dir := fs.String("out", "", "new or empty folder to write the export into")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w; %s", err, exportUsage)
	}
	if fs.NArg() > 0 || *dir == "" {
		return errors.New(exportUsage)
	}
	d, err := openData(*data)
	if err != nil {
		return err
	}
	defer d.Close()
	// an older database may lack tables a later start made; both calls only create what is missing
	if err := memory.Migrate(ctx, d); err != nil {
		return err
	}
	if err := projects.Migrate(ctx, d); err != nil {
		return err
	}
	if err := mirror.Export(ctx, d, *dir, version, time.Now()); err != nil {
		return err
	}
	m, err := mirror.ReadManifest(*dir)
	if err != nil {
		return err
	}
	if err := mirror.VerifyDir(*dir, m); err != nil {
		return err
	}
	fmt.Fprintf(out, "exported %d files to %s\n", len(m.Files), *dir)
	// the files keep the pages' names (an import needs that); say which ones a vault in Obsidian would hide or could
	// not link to
	for _, f := range m.Files {
		if why := mirror.ObsidianProblem(f.Path); why != "" && f.Path != mirror.ProjectsName {
			fmt.Fprintf(out, "note: %s: %s (in Obsidian)\n", f.Path, why)
		}
	}
	return nil
}
