package mirror

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// State is what a page of the folder meets in the memory it goes into (the values of mcp.ImportState).
type State int

const (
	New State = iota
	Same
	Differs
)

// Sink is the memory an import writes pages to. Check judges a page as the memory's own write would and writes
// nothing; Write checks again and writes it. mcp.Server's ImportCheck and ImportPage are what the command passes.
type Sink struct {
	Check func(ctx context.Context, page, body string) (State, []string, error)
	Write func(ctx context.Context, page, body string) (State, []string, error)
	// Secrets says why a page Check refused holds what looks like a secret, and the name to tell it by, which is not the
	// path when the secret is there. Such a page is left out and told, and does not stop the rest. Nil: it does.
	Secrets func(page, body string) (name string, reasons []string)
	// CheckProjects judges projects.json with the rules of the tools that write those entries (projects_link,
	// settings_set), returns the reasons it is refused, and replaces the entries it normalises (a repository address, a
	// setting's value) with what those tools would have stored. An entry with what looks like a secret it takes out, and
	// says so in leftOut. Nil: nothing is checked.
	CheckProjects func(pj *Projects) (refused, leftOut []string)
	// Prepare runs once, after every check has passed and before the first write: what must change in the database for
	// the pages to be written (the language) and must not change if the import is refused. Nil: nothing.
	Prepare func(ctx context.Context) error
	// Stamp sets the dates and the author of a page this import has just written to the ones the export holds. Called
	// only for a page whose manifest entry has them (a format 1 export has none: the page keeps the import's).
	Stamp func(ctx context.Context, page, created, updated, by string) error
}

// ProjectsRefusal is the key of a Report's Refused for projects.json.
const ProjectsRefusal = ProjectsName

// Report is what an import did, page by page.
type Report struct {
	Language string
	Written  []string
	// Same are the pages that were there already with this very text: nothing to do, nothing wrong.
	Same []string
	// Skipped are the pages and project entries that exist with other content; an import never replaces them.
	Skipped []string
	// Refused are the pages the memory's rules refuse, with the reasons; when any, nothing is written.
	Refused map[string][]string
	// LeftOut are the pages and project entries that hold what looks like a secret, each with why, never the secret.
	LeftOut []string
	// Projects counts the places, settings and ignored folders written.
	Projects int
}

// Clean says whether everything in the folder is now in the database as it was in the folder.
func (r Report) Clean() bool {
	return len(r.Skipped) == 0 && len(r.Refused) == 0 && len(r.LeftOut) == 0
}

// ReadFolder verifies a folder against its manifest (every listed file present with its sha256, nothing else there)
// and returns the manifest and the pages by path. A folder that fails is not read at all.
func ReadFolder(dir string) (Manifest, map[string]string, Projects, error) {
	m, err := ReadManifest(dir)
	if err != nil {
		return Manifest{}, nil, Projects{}, err
	}
	if err := VerifyDir(dir, m); err != nil {
		return Manifest{}, nil, Projects{}, fmt.Errorf("%s does not match its manifest: %w", dir, err)
	}
	pages := map[string]string{}
	var pj Projects
	havePJ := false
	for _, f := range m.Files {
		b, err := ReadCapped(filepath.Join(dir, filepath.FromSlash(f.Path)), min(f.Size, MaxFileSize))
		if err != nil {
			return Manifest{}, nil, Projects{}, err
		}
		if f.Path == ProjectsName {
			if err := json.Unmarshal(b, &pj); err != nil {
				return Manifest{}, nil, Projects{}, fmt.Errorf("%s: %w", ProjectsName, err)
			}
			if pj.FormatVersion < 1 || pj.FormatVersion > ProjectsFormatVersion {
				return Manifest{}, nil, Projects{}, fmt.Errorf("%s: format version %d is not one this program reads (up to %d)", ProjectsName, pj.FormatVersion, ProjectsFormatVersion)
			}
			havePJ = true
			continue
		}
		pages[f.Path] = withoutAliases(string(b))
	}
	if !havePJ {
		return Manifest{}, nil, Projects{}, fmt.Errorf("%s lists no %s", ManifestName, ProjectsName)
	}
	return m, pages, pj, nil
}

// Import writes what a verified folder holds into the database: every page through sink, then the projects' places,
// settings and ignored folders. Nothing is replaced: what exists with other content is skipped and told. All pages are
// judged before one is written, so a page the memory would refuse stops the import with nothing changed. The caller has
// made the database's language the manifest's (the page rules depend on it) and holds the database to itself.
func Import(ctx context.Context, d *sql.DB, dir string, sink Sink, now time.Time) (Report, error) {
	m, pages, pj, err := ReadFolder(dir)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Language: m.Language, Refused: map[string][]string{}}
	meta := map[string]ManifestFile{}
	for _, f := range m.Files {
		if err := f.checkFuture(now); err != nil {
			return Report{}, err
		}
		meta[f.Path] = f
	}
	names := make([]string, 0, len(pages))
	for p := range pages {
		names = append(names, p)
	}
	sort.Strings(names)

	// the memory keys a page without regard to case, so two pages that differ only in it are one page: refuse them
	// instead of letting the second be taken for «a page with other content»
	byFold := map[string]string{}
	for _, p := range names {
		if first, ok := byFold[strings.ToLower(p)]; ok {
			rep.Refused[p] = append(rep.Refused[p], "differs only in case from "+first+": the memory would take them for one page")
			continue
		}
		byFold[strings.ToLower(p)] = p
	}
	// every check, of pages, projects and settings, before the first write: a refusal writes nothing
	kept := names[:0:0]
	for _, p := range names {
		_, reasons, err := sink.Check(ctx, p, pages[p])
		if err != nil {
			return rep, fmt.Errorf("%s: %w", p, err)
		}
		if len(reasons) > 0 && sink.Secrets != nil {
			if name, why := sink.Secrets(p, pages[p]); len(why) > 0 {
				rep.LeftOut = append(rep.LeftOut, name+": "+strings.Join(why, "; "))
				continue
			}
		}
		if len(reasons) > 0 {
			rep.Refused[p] = append(rep.Refused[p], reasons...)
		}
		kept = append(kept, p)
	}
	names = kept
	if sink.CheckProjects != nil {
		reasons, leftOut := sink.CheckProjects(&pj)
		if len(reasons) > 0 {
			rep.Refused[ProjectsRefusal] = reasons
		}
		rep.LeftOut = append(rep.LeftOut, leftOut...)
	}
	if len(rep.Refused) > 0 {
		return rep, nil
	}
	if sink.Prepare != nil {
		if err := sink.Prepare(ctx); err != nil {
			return rep, err
		}
	}
	for _, p := range names {
		st, reasons, err := sink.Write(ctx, p, pages[p])
		switch {
		case err != nil:
			return rep, fmt.Errorf("%s: %w", p, err)
		case len(reasons) > 0:
			rep.Refused[p] = reasons
		case st == Differs:
			rep.Skipped = append(rep.Skipped, p+": a page with other content is there already")
		default:
			// a page that is there with the same text may be one an interrupted import wrote and never stamped:
			// stamping changes nothing when the values already are the export's
			if f := meta[p]; sink.Stamp != nil && (f.Created != "" || f.Updated != "" || f.By != "") {
				by := f.By
				// the first start's saved views are told by author «kedalio» (planImportLanguage): an export
				// cannot make a page one of them
				if by == "kedalio" && strings.HasPrefix(p, "views/") {
					by = ""
				}
				if err := sink.Stamp(ctx, p, f.Created, f.Updated, by); err != nil {
					return rep, fmt.Errorf("%s: %w", p, err)
				}
			}
			if st == Same {
				rep.Same = append(rep.Same, p)
			} else {
				rep.Written = append(rep.Written, p)
			}
		}
	}
	if len(rep.Refused) > 0 {
		return rep, nil
	}
	if err := importProjects(ctx, d, pj, now, &rep); err != nil {
		return rep, err
	}
	return rep, nil
}

// importProjects writes the project entries in one transaction. A place or a setting that exists is left alone: with
// the same content it is nothing, with another it is told as skipped.
func importProjects(ctx context.Context, d *sql.DB, pj Projects, now time.Time, rep *Report) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := now.UTC().Format(time.RFC3339)
	for _, pr := range pj.Projects {
		for _, pl := range pr.Places {
			var path, branch string
			err := tx.QueryRowContext(ctx, "select path, branch from project_places where kind = ? and value = ?", pl.Kind, pl.Value).Scan(&path, &branch)
			switch {
			case err == nil && path == pr.Path && branch == pl.Branch:
			case err == nil:
				rep.Skipped = append(rep.Skipped, fmt.Sprintf("place %s %s: already belongs to %s", pl.Kind, pl.Value, path))
			case errors.Is(err, sql.ErrNoRows):
				if _, err := tx.ExecContext(ctx, "insert into project_places (kind, value, path, branch, created) values (?, ?, ?, ?, ?)",
					pl.Kind, pl.Value, pr.Path, pl.Branch, stamp); err != nil {
					return err
				}
				rep.Projects++
			default:
				return err
			}
		}
		names := make([]string, 0, len(pr.Settings))
		for n := range pr.Settings {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			var have string
			want := string(pr.Settings[n])
			err := tx.QueryRowContext(ctx, "select value from project_settings where path = ? and name = ?", pr.Path, n).Scan(&have)
			switch {
			case err == nil && sameJSON(have, want):
			case err == nil:
				rep.Skipped = append(rep.Skipped, fmt.Sprintf("setting %s of %s: it has another value already", n, pr.Path))
			case errors.Is(err, sql.ErrNoRows):
				if _, err := tx.ExecContext(ctx, "insert into project_settings (path, name, value) values (?, ?, ?)", pr.Path, n, want); err != nil {
					return err
				}
				rep.Projects++
			default:
				return err
			}
		}
	}
	for _, dir := range pj.Ignored {
		res, err := tx.ExecContext(ctx, "insert or ignore into folder_ignores (dir, created) values (?, ?)", dir, stamp)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			rep.Projects++
		}
	}
	return tx.Commit()
}

// sameJSON compares two JSON texts by value, so that the formatting of the export does not make a setting differ.
func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return string(xb) == string(yb)
}
