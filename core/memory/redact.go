package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Redacted is what Redact did to one revision: how many values it replaced in the body, whether that revision is the
// live page (so the page, its links and its index were rewritten too), how many it replaced in the text a removed page
// keeps and how many rows of fact_conflicts it rewrote.
type Redacted struct {
	Path      string
	Rev       int
	Replaced  int
	Live      bool
	Removed   int
	Conflicts int
}

// Redact rewrites one stored revision of a page in place, its body passed through redact (which returns the new body
// and how many values it replaced), and never adds a revision: it is for taking a secret out of the history without
// losing the history. rev 0 is the live page. When the revision is the live one the page itself, its links and its
// derived indexes are rewritten too, in the same transaction; the facts compared from the page (fact_conflicts) are
// passed through redact as well, since they hold lines of its old versions. With dry the counts come back and nothing
// is written. A revision that is not there, or a deleted page asked for as rev 0, is an error.
func (s *Store) Redact(ctx context.Context, path string, rev int, redact func(string) (string, int), dry bool) (Redacted, error) {
	p, err := CleanPath(path)
	if err != nil {
		return Redacted{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Redacted{}, err
	}
	defer tx.Rollback()

	var liveRev, deleted int
	err = tx.QueryRowContext(ctx, "select rev, deleted from docs where path = ?", p).Scan(&liveRev, &deleted)
	if err == sql.ErrNoRows {
		liveRev = -1
	} else if err != nil {
		return Redacted{}, err
	}
	if rev == 0 {
		if liveRev < 0 || deleted != 0 {
			return Redacted{}, fmt.Errorf("%s: no live page", p)
		}
		rev = liveRev
	}
	out := Redacted{Path: p, Rev: rev, Live: rev == liveRev && deleted == 0}

	var body string
	err = tx.QueryRowContext(ctx, "select body from revisions where path = ? and rev = ?", p, rev).Scan(&body)
	if err == sql.ErrNoRows {
		return Redacted{}, fmt.Errorf("%s@%d: no such revision", p, rev)
	} else if err != nil {
		return Redacted{}, err
	}
	clean, n := redact(body)
	out.Replaced = n

	// a removed page keeps its last text in docs (Remove only marks it), which is not any revision's row: it is
	// redacted with whichever revision of the page is named
	var removedClean string
	if liveRev >= 0 && deleted != 0 {
		var kept string
		if err := tx.QueryRowContext(ctx, "select body from docs where path = ?", p).Scan(&kept); err != nil {
			return Redacted{}, err
		}
		removedClean, out.Removed = redact(kept)
	}

	type fact struct{ old, new, day string }
	var facts []fact
	rows, err := tx.QueryContext(ctx, "select old, new, day from fact_conflicts where path = ?", p)
	if err != nil {
		return Redacted{}, err
	}
	for rows.Next() {
		var f fact
		if err := rows.Scan(&f.old, &f.new, &f.day); err != nil {
			rows.Close()
			return Redacted{}, err
		}
		facts = append(facts, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Redacted{}, err
	}

	if dry {
		for _, f := range facts {
			_, a := redact(f.old)
			_, b := redact(f.new)
			if a+b > 0 {
				out.Conflicts++
			}
		}
		return out, nil
	}

	if n > 0 {
		if _, err := tx.ExecContext(ctx, "update revisions set body = ? where path = ? and rev = ?", clean, p, rev); err != nil {
			return Redacted{}, err
		}
		if out.Live {
			if err := s.rewriteLive(ctx, tx, p, clean); err != nil {
				return Redacted{}, err
			}
		}
	}
	if out.Removed > 0 {
		if _, err := tx.ExecContext(ctx, "update docs set body = ? where path = ? and deleted != 0", removedClean, p); err != nil {
			return Redacted{}, err
		}
	}
	for _, f := range facts {
		o, a := redact(f.old)
		w, b := redact(f.new)
		if a+b == 0 {
			continue
		}
		// the key is (path, old, new): the row goes and its redacted twin comes in, once even when two collapse
		if _, err := tx.ExecContext(ctx, "delete from fact_conflicts where path = ? and old = ? and new = ?", p, f.old, f.new); err != nil {
			return Redacted{}, err
		}
		if _, err := tx.ExecContext(ctx, "insert or ignore into fact_conflicts (path, old, new, day) values (?, ?, ?, ?)", p, o, w, f.day); err != nil {
			return Redacted{}, err
		}
		out.Conflicts++
	}
	// in the same transaction, so a core running in another process sees the past changed (its cached snapshots go stale)
	if err := bumpEpoch(ctx, tx); err != nil {
		return Redacted{}, err
	}
	err = tx.Commit()
	s.graphChanged() // a page body is cleaned: its ended relations may read differently
	return out, err
}

// rewriteLive gives a live page a new body without a revision, and makes what derives from the body follow it.
func (s *Store) rewriteLive(ctx context.Context, tx *sql.Tx, p, body string) error {
	title := TitleOf(p, body)
	if _, err := tx.ExecContext(ctx, "update docs set body = ?, title = ? where path = ?", body, title, p); err != nil {
		return err
	}
	if err := setLinks(ctx, tx, p, body); err != nil {
		return err
	}
	if taskIDRe.MatchString(p) && s.tasks != nil {
		if err := s.tasks.IndexTask(ctx, tx, p, body); err != nil {
			return err
		}
	}
	if !isTaskPage(p) && s.idx != nil {
		return s.idx.IndexPage(ctx, tx, p, title, indexedBody(body))
	}
	return nil
}

// Removal is what takes the place of a forgotten text.
const Removal = "[removed]"

// Count is how many places hold a text, and how many times in all.
type Count struct{ Places, Times int }

func (c *Count) add(n int) {
	if n > 0 {
		c.Places++
		c.Times += n
	}
}

// The places Forget rewrites, as it names them.
const (
	forgetLivePages = "live pages"
	forgetOldPages  = "old versions of pages"
	forgetLiveTasks = "live tasks"
	forgetOldTasks  = "old versions of tasks"
	forgetDocuments = "documents of collections"
	forgetActivity  = "activity log"
)

// ForgetPlaces is the order the places are told in; a place not listed is the name of a table.
var ForgetPlaces = []string{forgetLivePages, forgetOldPages, forgetLiveTasks, forgetOldTasks, forgetDocuments, forgetActivity}

// Forgotten is where Forget found a text.
type Forgotten struct {
	// Found is what is rewritten, Kept what holds it and stays (by table.column).
	Found, Kept map[string]Count
	// Paths is how many page paths hold it, Files how many documents have a file that is not text and holds it, or
	// whose text did: neither can be rewritten.
	Paths, Files int
}

// forgetColumns are the text columns rewritten where they are, beside the pages. Whatever holds the text and is not
// here, nor derived from a page, is told and left: keys, hashes, names a sign-in is revoked by, settings of the
// instance (rewriting them would break it) and the authors of the revisions.
var forgetColumns = map[string]string{
	"revisions.body":                  "",
	"search_chunks.title":             forgetDocuments,
	"search_chunks.context":           forgetDocuments,
	"search_chunks.text":              forgetDocuments,
	"search_chunks.heading":           forgetDocuments,
	"search_chunks.locator":           forgetDocuments,
	"search_documents.title":          forgetDocuments,
	"search_documents.origin":         forgetDocuments,
	"search_collections.name":         "search_collections",
	"search_collections.origin":       "search_collections",
	"search_document_originals.name":  forgetDocuments,
	"search_document_originals.bytes": forgetDocuments,
	"fact_conflicts.old":              "fact_conflicts",
	"fact_conflicts.new":              "fact_conflicts",
	"activity.paths":                  forgetActivity,
	"activity.question":               forgetActivity,
	"passkeys.name":                   "passkeys",
	"sessions.agent":                  "sessions",
	"oauth_clients.name":              "oauth_clients",
	"approvals.client":                "approvals",
	"approvals.agent":                 "approvals",
	"approvals.ip":                    "approvals",
	"approvals.params":                "approvals",
	"project_settings.value":          "project_settings",
	"project_places.value":            "project_places",
	"project_places.branch":           "project_places",
	"folder_ignores.dir":              "folder_ignores",
	"upkeep_runs.report":              "upkeep_runs",
	"upkeep_dismissed.key":            "upkeep_dismissed",
}

// forgetDerived are the columns rewriteLive makes anew from a body: not counted, and not told as left.
var forgetDerived = map[string]bool{
	"docs.title": true, "docs.body": true, "links.dst": true, "links.rel": true,
	"task_index.title": true, "task_index.labels": true, "task_index.project": true, "task_index.parent": true,
	"task_index.for_": true, "task_index.assigned_to": true, "task_index.worked_by": true,
	"task_index.waiting_on": true, "task_index.ref": true, "task_index.stage": true, "task_rels.target": true,
	"task_rels.key": true,
}

// Forget takes every match of re out of the database, in one transaction: pages and all their revisions, which keep
// their number, date and author, documents, the activity log and the other texts of forgetColumns. With dry it only
// counts. The bytes it frees are the caller's to scrub from the file.
func (s *Store) Forget(ctx context.Context, re *regexp.Regexp, dry bool) (Forgotten, error) {
	out := Forgotten{Found: map[string]Count{}, Kept: map[string]Count{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: dry})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	times := func(text string) int { return len(re.FindAllStringIndex(text, -1)) }
	clean := func(text string) string { return re.ReplaceAllLiteralString(text, Removal) }
	found := func(place string, n int) {
		c := out.Found[place]
		c.add(n)
		out.Found[place] = c
	}
	placeOf := func(path, page, task string) string {
		if strings.HasPrefix(path, "tasks/") {
			return task
		}
		return page
	}

	// the pages first: what derives from a body follows it before the other tables are read
	holds := func(row []any) bool {
		return slices.ContainsFunc(row, func(v any) bool {
			switch v := v.(type) {
			case string:
				return re.MatchString(v)
			case []byte:
				return re.Match(v)
			}
			return false
		})
	}
	pages, err := rowsOf(ctx, tx, holds, "select path, body, rev, deleted from docs")
	if err != nil {
		return out, err
	}
	// counted as the live page: its own row in revisions is not counted a second time as an old version
	counted := map[string]bool{}
	for _, r := range pages {
		path, body := r[0].(string), r[1].(string)
		n := times(body)
		if n == 0 {
			continue
		}
		live := r[3].(int64) == 0
		if live {
			found(placeOf(path, forgetLivePages, forgetLiveTasks), n)
			counted[fmt.Sprint(path, "@", r[2])] = true
		} else {
			found(placeOf(path, forgetOldPages, forgetOldTasks), n)
		}
		switch {
		case dry:
		case live:
			// its vector was made from the old text, and is made again when missing
			if _, err = tx.ExecContext(ctx, "delete from page_vectors where path = ?", path); err == nil {
				err = s.rewriteLive(ctx, tx, path, clean(body))
			}
		default:
			_, err = tx.ExecContext(ctx, "update docs set body = ?, title = ? where path = ?",
				clean(body), TitleOf(path, clean(body)), path)
		}
		if err != nil {
			return out, err
		}
	}

	paths := map[string]bool{}
	files, documents := map[string]bool{}, map[string]int{}
	tables, err := rowsOf(ctx, tx, nil, `select name, coalesce(sql, '') from sqlite_master where type = 'table' and name not like 'sqlite\_%' escape '\'`)
	if err != nil {
		return out, err
	}
	// a full-text table and its shadow tables are built from another one: the caller rebuilds them
	var fts []string
	for _, t := range tables {
		if strings.Contains(strings.ToLower(t[1].(string)), "using fts") {
			fts = append(fts, t[0].(string))
		}
	}
	for _, t := range tables {
		table := t[0].(string)
		if slices.ContainsFunc(fts, func(f string) bool { return table == f || strings.HasPrefix(table, f+"_") }) {
			continue
		}
		cols, err := rowsOf(ctx, tx, nil, "select name from pragma_table_info(?)", table)
		if err != nil {
			return out, err
		}
		names := make([]string, len(cols))
		list := "rowid"
		for i, c := range cols {
			names[i] = c[0].(string)
			list += `, "` + names[i] + `"`
		}
		rows, err := rowsOf(ctx, tx, holds, `select `+list+` from "`+table+`"`)
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			rowid, values := r[0], r[1:]
			of := map[string]string{}
			for i, v := range values {
				switch v := v.(type) {
				case string:
					of[names[i]] = v
				case []byte:
					of[names[i]] = string(v)
				}
			}
			// the chunks of a page are rewritten with the page; a document's are the only copy of its text
			if table == "search_chunks" && !strings.HasPrefix(of["path"], "doc:") {
				continue
			}
			perPlace := map[string]int{}
			for _, col := range names {
				text := of[col]
				n := times(text)
				at := table + "." + col
				if col == "path" || at == "moves.from_path" || at == "links.src" || at == "similar.src" || at == "similar.dst" {
					if n > 0 && !strings.HasPrefix(text, "doc:") {
						paths[text] = true
					}
					continue
				}
				// what derives from a page followed its body above: rewritten here it would change for pages that do not hold
				// the text as it is (a name in a key is in lower case)
				if n == 0 || forgetDerived[at] {
					continue
				}
				var document string
				switch table {
				case "search_chunks":
					document = strings.TrimPrefix(of["path"], "doc:")
				case "search_documents":
					document = of["id"]
				case "search_document_originals":
					document = of["document"]
				}
				if document != "" {
					files[document] = true
				}
				place, rewrite := forgetColumns[at]
				value := any(clean(text))
				if at == "search_document_originals.bytes" {
					if !isText(text) {
						continue
					}
					value = []byte(clean(text))
				}
				if at == "revisions.body" {
					if !counted[fmt.Sprint(of["path"], "@", values[slices.Index(names, "rev")])] {
						place = placeOf(of["path"], forgetOldPages, forgetOldTasks)
					}
				}
				switch {
				case rewrite && document != "":
					documents[document] += n
				case rewrite:
					if place != "" {
						perPlace[place] += n
					}
				default:
					c := out.Kept[at]
					c.add(n)
					out.Kept[at] = c
					continue
				}
				if dry {
					continue
				}
				if err := replaceValue(ctx, tx, table, col, rowid, value); err != nil {
					return out, err
				}
				if err := followValue(ctx, tx, table, col, rowid, value); err != nil {
					return out, err
				}
			}
			for place, n := range perPlace {
				found(place, n)
			}
		}
	}

	// a file that is not text stays; it counts when it holds the text or its document's text did
	for id := range files {
		var bytes []byte
		err := tx.QueryRowContext(ctx, "select bytes from search_document_originals where document = ?", id).Scan(&bytes)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return out, err
		}
		if !isText(string(bytes)) {
			out.Files++
		}
	}
	// a document is one place, however many of its rows hold the text
	for _, n := range documents {
		found(forgetDocuments, n)
	}
	out.Paths = len(paths)
	if dry || len(out.Found) == 0 {
		return out, nil
	}
	if err := bumpEpoch(ctx, tx); err != nil {
		return out, err
	}
	err = tx.Commit()
	s.graphChanged()
	return out, err
}

// isText says whether a document's file can be rewritten as text; a PDF can read as text and would break.
func isText(b string) bool {
	return utf8.ValidString(b) && !strings.HasPrefix(b, "%PDF") && !strings.ContainsRune(b, 0)
}

// replaceValue writes one value. Where two rows collapse onto one key the last stays, except a document or a
// collection, whose rows hold other data: it takes its row number to stay apart.
func replaceValue(ctx context.Context, tx *sql.Tx, table, col string, rowid, value any) error {
	if table == "search_documents" || table == "search_collections" {
		set := `update "` + table + `" set "` + col + `" = ? where rowid = ?`
		if _, err := tx.ExecContext(ctx, set, value, rowid); err == nil {
			return nil
		}
		_, err := tx.ExecContext(ctx, set, fmt.Sprint(value, " (", rowid, ")"), rowid)
		return err
	}
	_, err := tx.ExecContext(ctx, `update or replace "`+table+`" set "`+col+`" = ? where rowid = ?`, value, rowid)
	return err
}

// followValue keeps what is computed from a document's text in step: a chunk's vectors, a file's size and hash.
func followValue(ctx context.Context, tx *sql.Tx, table, col string, rowid, value any) error {
	var err error
	switch {
	case table == "search_chunks":
		_, err = tx.ExecContext(ctx, "update search_chunks set model = null, vec = null, q8 = null where rowid = ?", rowid)
	case table == "search_document_originals" && col == "bytes":
		b := value.([]byte)
		sum := sha256.Sum256(b)
		_, err = tx.ExecContext(ctx, "update search_document_originals set size = ?, sha256 = ? where rowid = ?",
			len(b), hex.EncodeToString(sum[:]), rowid)
	}
	return err
}

// rowsOf reads an answer to its end, so that the connection is free to write while the rows are gone through, and holds
// only those keep wants (all when nil): the versions of every page may be more than the memory of a small server.
func rowsOf(ctx context.Context, tx *sql.Tx, keep func([]any) bool, query string, args ...any) ([][]any, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out [][]any
	for rows.Next() {
		values, into := make([]any, len(cols)), make([]any, len(cols))
		for i := range values {
			into[i] = &values[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		if keep == nil || keep(values) {
			out = append(out, values)
		}
	}
	return out, rows.Err()
}
