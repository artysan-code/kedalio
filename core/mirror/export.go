package mirror

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Export writes the plain-text copy of an open database into dir: every live page as a file, projects.json, and the
// manifest last, so that a folder with a manifest is a folder that was written to the end. dir must not exist or be
// empty; it is made 0700 and every file 0600 (the pages are the owner's, not the umask's). Everything is read in one
// read transaction, so the files are one moment of the instance even while the core runs.
//
// Left out on purpose: the documents of source collections (they are in the search index, not pages) and their hub
// pages (kind `source`, which would point at documents the copy does not hold; what a web chat said, under web/, is a
// source too and does leave, or who uses only the web would take away an empty folder), and revisions (history is the backups'
// business). Page paths that differ only in case abort the export. The tables projects.Migrate makes must exist.
//
// If it fails after it began, it removes what it wrote; a folder that was there before is left as it was found.
func Export(ctx context.Context, d *sql.DB, dir, kedalioVersion string, now time.Time) (err error) {
	created, err := prepareDir(dir)
	if err != nil {
		return err
	}
	// Every write goes through the root, so a folder swapped for a symbolic link after the emptiness check cannot
	// lead a write out of dir.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if afterPrepare != nil {
		afterPrepare(dir)
	}
	// only what this run created, appended after the create succeeded: cleanup never removes a file that was there
	var written []string
	defer func() {
		if err == nil {
			return
		}
		for _, f := range written {
			_ = root.Remove(f)
		}
		// empty subfolders made on the way; Remove refuses a folder that holds anything
		for _, f := range written {
			for p := path.Dir(f); p != "."; p = path.Dir(p) {
				_ = root.Remove(p)
			}
		}
		if created {
			_ = os.Remove(dir)
		}
	}()
	write := func(file string, data []byte) error {
		if err := root.MkdirAll(path.Dir(file), 0o700); err != nil {
			return err
		}
		f, err := root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		written = append(written, file)
		if _, err := f.Write(data); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}

	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	m := Manifest{KedalioVersion: kedalioVersion, Created: now.UTC().Truncate(time.Second)}
	if err := tx.QueryRowContext(ctx, "select v from memory_meta where k = 'language'").Scan(&m.Language); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	rows, err := tx.QueryContext(ctx, "select path, body, created, updated, by from docs where deleted = 0 and (coalesce(kind, '') != 'source' or path like 'web/%.web%.md') order by path")
	if err != nil {
		return err
	}
	var views []View
	seen := map[string]string{}
	for rows.Next() {
		var page, body, created, updated, by string
		if err := rows.Scan(&page, &body, &created, &updated, &by); err != nil {
			rows.Close()
			return err
		}
		file, err := PageFile(page)
		if err != nil {
			rows.Close()
			return err
		}
		folded := strings.ToLower(file)
		if other, ok := seen[folded]; ok {
			rows.Close()
			return fmt.Errorf("pages %q and %q differ only in case: a folder that ignores case cannot hold both", other, file)
		}
		seen[folded] = file
		// Obsidian reads `aliases:`; the memory's `aka:` stays the source and the import takes the added line away
		out := []byte(withAliases(body))
		if err := write(file, out); err != nil {
			rows.Close()
			return err
		}
		mf := HashBytes(file, out)
		mf.Created, mf.Updated, mf.By = created, updated, by
		m.Files = append(m.Files, mf)
		if rest, ok := strings.CutPrefix(page, "views/"); ok && strings.HasSuffix(rest, ".md") {
			views = append(views, View{Name: strings.TrimSuffix(rest, ".md"), Page: page})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	pj, err := readProjects(ctx, tx)
	if err != nil {
		return err
	}
	pj.Views = views
	pj.FormatVersion = ProjectsFormatVersion
	b, err := json.MarshalIndent(pj, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := write(ProjectsName, b); err != nil {
		return err
	}
	m.Files = append(m.Files, HashBytes(ProjectsName, b))

	if err := WriteManifest(dir, m); err != nil {
		// the manifest is ours unless it was there already (the create is exclusive)
		if !errors.Is(err, os.ErrExist) {
			written = append(written, ManifestName)
		}
		return err
	}
	return nil
}

// readProjects reads what projects.json holds besides the views: every project that has a place or a setting, with
// them, in a fixed order so that two exports of one database are the same bytes.
func readProjects(ctx context.Context, tx *sql.Tx) (Projects, error) {
	byPath := map[string]*Project{}
	get := func(p string) *Project {
		if byPath[p] == nil {
			byPath[p] = &Project{Path: p}
		}
		return byPath[p]
	}
	rows, err := tx.QueryContext(ctx, "select path, kind, value, branch from project_places order by path, kind, value")
	if err != nil {
		return Projects{}, err
	}
	for rows.Next() {
		var p string
		var pl Place
		if err := rows.Scan(&p, &pl.Kind, &pl.Value, &pl.Branch); err != nil {
			rows.Close()
			return Projects{}, err
		}
		get(p).Places = append(get(p).Places, pl)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Projects{}, err
	}
	rows.Close()

	rows, err = tx.QueryContext(ctx, "select path, name, value from project_settings order by path, name")
	if err != nil {
		return Projects{}, err
	}
	for rows.Next() {
		var p, name, value string
		if err := rows.Scan(&p, &name, &value); err != nil {
			rows.Close()
			return Projects{}, err
		}
		pr := get(p)
		if pr.Settings == nil {
			pr.Settings = map[string]json.RawMessage{}
		}
		raw := json.RawMessage(value)
		if !json.Valid(raw) {
			raw, _ = json.Marshal(value)
		}
		pr.Settings[name] = raw
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Projects{}, err
	}
	rows.Close()

	out := Projects{Projects: []Project{}}
	for _, p := range byPath {
		out.Projects = append(out.Projects, *p)
	}
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].Path < out.Projects[j].Path })

	rows, err = tx.QueryContext(ctx, "select dir from folder_ignores order by dir")
	if err != nil {
		return Projects{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var dir string
		if err := rows.Scan(&dir); err != nil {
			return Projects{}, err
		}
		out.Ignored = append(out.Ignored, dir)
	}
	return out, rows.Err()
}

// prepareDir makes dir (0700) if it is not there, accepts an empty one, and refuses anything else. created says
// whether this call made it.
func prepareDir(dir string) (created bool, err error) {
	if dir == "" || path.Clean(filepath.ToSlash(dir)) == "." {
		return false, errors.New("export folder: give a folder with -out")
	}
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return true, os.MkdirAll(dir, 0o700)
	case err != nil:
		return false, err
	case !info.IsDir():
		return false, fmt.Errorf("%s is not a folder", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	if len(entries) > 0 {
		return false, fmt.Errorf("%s is not empty: an export goes into a new or empty folder", dir)
	}
	// a folder that was there may have been made with a loose mode; chmod fails on one the caller does not own
	if err := os.Chmod(dir, 0o700); err != nil {
		return false, fmt.Errorf("%s: cannot make it owner-only: %w", dir, err)
	}
	return false, nil
}

// afterPrepare is a test hook: it runs between the emptiness check and the first write.
var afterPrepare func(dir string)
