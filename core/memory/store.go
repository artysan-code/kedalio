// Package memory is the account's memory: Markdown pages with a path, in the core's SQLite database.
//
// Every write keeps the version it replaces (revisions), so any page can be read as it was and put back; nothing is
// ever removed for good, a deletion is a revision that marks it gone. The links between pages ([[target]] or
// [[target|label]], as Obsidian writes them) are kept per page for the graph and the backlinks, with the name of the
// relation when the page names one. Every write of a page goes to the search index (Indexer) in the same transaction.
//
// No structure is imposed: a path is a folder/name.md the client chooses. One prefix is reserved, tasks/, where the
// tasks keep one page each. Every other page carries its kind in its front matter, written here when the writer left
// it out.
package memory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"kedalio/core/db"
	"kedalio/core/frontmatter"
)

// Migrations are the memory's tables, one step each, only ever appended to.
var Migrations = []string{`
create table docs (
  path text primary key, title text not null, body text not null, rev integer not null,
  created text not null, updated text not null, by text not null, deleted integer not null default 0,
  kind text);
create index docs_live on docs(path) where deleted = 0;
create table revisions (
  path text not null, rev integer not null, at text not null, by text not null, op text not null, body text not null,
  primary key (path, rev));
create index revisions_at on revisions(at);
create table links (src text not null, dst text not null, rel text not null default '', primary key (src, dst, rel));
create index links_dst on links (dst);
create table memory_meta (k text primary key, v text not null);
insert into memory_meta (k, v) values ('writes_all', '0'), ('writes_pages', '0');`,
	// the pages near each other by meaning (similar.go): a page's vector, and its nearest pages with the cosine
	`create table page_vectors (path text primary key, rev integer not null, model text not null, vec blob not null);
create table similar (src text not null, dst text not null, w real not null, primary key (src, dst));
create index similar_dst on similar (dst);`,
	// facts in time (conflicts.go): the pairs of lines that may say the same fact twice, and the rev of each page whose
	// new lines were last compared; pages that exist now start as compared, so only later writes are looked at
	`create table fact_conflicts (path text not null, old text not null, new text not null, day text not null, primary key (path, old, new));
create table fact_checked (path text primary key, rev integer not null);
insert into fact_checked select path, rev from docs where deleted = 0;`}

// Migrate brings the memory's tables up to date.
func Migrate(ctx context.Context, sqldb *sql.DB) error {
	if err := db.Migrate(ctx, sqldb, "memory", Migrations); err != nil {
		return err
	}
	if err := migrateMoves(ctx, sqldb); err != nil {
		return err
	}
	if err := migrateHeads(ctx, sqldb); err != nil {
		return err
	}
	return migrateAsOf(ctx, sqldb)
}

// Indexer keeps the search index in step with the pages, inside the page's own write transaction.
type Indexer interface {
	IndexPage(ctx context.Context, tx *sql.Tx, path, title, body string) error
	RemovePage(ctx context.Context, tx *sql.Tx, path string) error
}

// TaskIndexer keeps the tasks' derived index in step with the task pages (`tasks/t-….md`), inside the page's own write
// transaction. A task is not in the search index; the task book finds tasks by its own query.
type TaskIndexer interface {
	IndexTask(ctx context.Context, tx *sql.Tx, path, body string) error
	DropTask(ctx context.Context, tx *sql.Tx, path string) error
}

// Op is what a revision did.
type Op string

const (
	OpWrite   Op = "write"
	OpDelete  Op = "delete"
	OpRestore Op = "restore"
)

// Info is what a listing says of a page.
type Info struct {
	Path string
	// Title is the page's front matter title, else its first heading, else its name.
	Title string
	// Kind is "" for a task or a page never given one.
	Kind    Kind
	Rev     int
	Created string
	Updated string
	By      string
	// Aka is the other names the page declares; filled by LivePages only.
	Aka []string
}

// Doc is a page.
type Doc struct {
	Info
	Body string
}

// Revision is a version of a page; a deletion's body is empty.
type Revision struct {
	Path string
	Rev  int
	At   string
	By   string
	Op   Op
	Body string
}

// HistoryEntry is a revision without its body.
type HistoryEntry struct {
	Path string
	Rev  int
	At   string
	By   string
	Op   Op
}

// ErrChanged is returned by WriteAt when the page is newer than the revision the writer read.
var ErrChanged = errors.New("changed meanwhile")

// Resolver resolves a [[target]] to a page path, "" when it points nowhere.
type Resolver func(target string) string

var (
	linkRe    = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|[^\]]*)?\]\]`)
	mdExt     = regexp.MustCompile(`(?i)\.md$`)
	fmTitle   = regexp.MustCompile(`(?m)^title:\s*["']?(.+?)["']?\s*$`)
	heading   = regexp.MustCompile(`(?m)^#\s+(.+)$`)
	labelLink = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?\|([^\]]*)\]\]`)
	plainLink = regexp.MustCompile(`\[\[([^\]|#]+)[^\]]*\]\]`)
	badChars  = regexp.MustCompile(`[<>:"|?*]`)
	taskIDRe  = regexp.MustCompile(`^tasks/(t-[\w-]+)\.md$`)
	logPathRe = regexp.MustCompile(`^tasks/t-[\w-]+/log\.md$`)
	slashes   = regexp.MustCompile(`/{2,}`)
)

func stripMD(s string) string { return mdExt.ReplaceAllString(s, "") }

// StripMD drops a trailing .md in any case, as the resolver does.
func StripMD(s string) string { return stripMD(s) }

func lastSegment(p string) string { return p[strings.LastIndex(p, "/")+1:] }

// isLogPath reports whether a path is a task's log episode, which is a page, not a task.
func isLogPath(p string) bool { return logPathRe.MatchString(p) }

// isTaskPage reports whether the task book owns the page.
func isTaskPage(p string) bool { return strings.HasPrefix(p, "tasks/") && !isLogPath(p) }

// MakeAkaResolver returns a resolver over a set of live paths: the exact path, else the shallowest page with that name.
// It also resolves a plain name (no "/") to the page that has it in its aka, last, so
// a page's own file name beats another page's aka. The match folds case with Unicode rules. A name that two pages
// share as aka resolves to none: guessing would send the link to the wrong page, and the audit reports it as broken.
func MakeAkaResolver(paths []string, akas map[string][]string) Resolver {
	byAka := map[string]string{}
	for p, names := range akas {
		seen := map[string]bool{}
		for _, n := range names {
			k := strings.ToLower(strings.TrimSpace(n))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			if _, dup := byAka[k]; dup {
				byAka[k] = ""
			} else {
				byAka[k] = p
			}
		}
	}
	live := map[string]bool{}
	for _, p := range paths {
		live[p] = true
	}
	exact := map[string]bool{}
	byName := map[string]string{}
	depth := func(p string) int { return strings.Count(p, "/") }
	for _, p := range paths {
		exact[p] = true
		name := strings.ToLower(lastSegment(p))
		cur, ok := byName[name]
		if !ok || depth(p) < depth(cur) || (depth(p) == depth(cur) && p < cur) {
			byName[name] = p
		}
	}
	return func(target string) string {
		t := stripMD(target)
		if exact[t+".md"] {
			return t + ".md"
		}
		if p := byName[strings.ToLower(lastSegment(t))+".md"]; p != "" {
			return p
		}
		if strings.Contains(t, "/") {
			return ""
		}
		if p := byAka[strings.ToLower(strings.TrimSpace(t))]; live[p] {
			return p
		}
		return ""
	}
}

// CleanPath returns a path the memory accepts: folders and a name ending in .md, no way out of the tree.
func CleanPath(p string) (string, error) {
	s := strings.TrimSpace(p)
	s = strings.ReplaceAll(s, "\\", "/")
	s = strings.TrimLeft(s, "/")
	s = slashes.ReplaceAllString(s, "/")
	withExt := s
	if !mdExt.MatchString(s) {
		withExt = s + ".md"
	}
	bad := s == "" || len(utf16.Encode([]rune(withExt))) > 300 || badChars.MatchString(withExt)
	for _, r := range withExt {
		if r < 32 {
			bad = true
		}
	}
	for _, seg := range strings.Split(withExt, "/") {
		if seg == "" || seg == "." || seg == ".." {
			bad = true
		}
	}
	if bad {
		return "", fmt.Errorf("not a document path: %s", p)
	}
	return withExt, nil
}

// TitleOf returns the title of a page: its front matter `title`, else its first heading, else its name.
func TitleOf(path, body string) string {
	if inner, _, ok := frontmatter.Split(body); ok {
		if t := fmTitle.FindStringSubmatch(inner); t != nil {
			return strings.TrimSpace(t[1])
		}
	}
	if h := heading.FindStringSubmatch(frontmatter.Text(body)); h != nil {
		return strings.TrimSpace(h[1])
	}
	return strings.TrimSpace(stripMD(lastSegment(path)))
}

// LinksIn returns the targets a page links to, as written ([[a/b|label]] gives "a/b"), without headings, once each.
func LinksIn(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range linkRe.FindAllStringSubmatch(body, -1) {
		t := stripMD(strings.TrimSpace(m[1]))
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// LedeOf returns the sentence under the title that says what a page is, without Markdown links.
func LedeOf(body string) string {
	lines := strings.Split(strings.TrimSpace(frontmatter.Text(body)), "\n")
	if strings.HasPrefix(lines[0], "# ") {
		lines = lines[1:]
	}
	first := ""
	for _, l := range lines {
		// a heading says where the text is, not what it says
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			first = l
			break
		}
	}
	first = strings.TrimSpace(first)
	first = labelLink.ReplaceAllString(first, "$2")
	first = plainLink.ReplaceAllStringFunc(first, func(m string) string {
		return lastSegment(plainLink.FindStringSubmatch(m)[1])
	})
	// 240 UTF-16 units: the length the lede has always been cut to
	if u := utf16.Encode([]rune(first)); len(u) > 240 {
		first = string(utf16.Decode(u[:240]))
	}
	return first
}

// Store is the memory over a database migrated with Migrate.
type Store struct {
	db  *sql.DB
	idx Indexer
	// Areas are the account's area names; AreasEN unless set (the instance sets them from the database's language).
	Areas Areas
	tasks TaskIndexer
	now   func() time.Time
	// factFails counts, per page and revision, the rounds in which the embedder failed on it (CheckConflicts)
	factMu    sync.Mutex
	factFails map[string]int
	// graphVer counts the writes that can change the recall graph (pages, links, similarity); graphHit is the graph
	// built at some version, reused until a write moves it on.
	graphVer atomic.Uint64
	graphMu  sync.Mutex
	// verConn is one connection kept for `pragma data_version`, which counts the commits of any other connection:
	// another process's (redact, restore, a reindex) and this process's own writer connections.
	verMu       sync.Mutex
	verConn     *sql.Conn
	verGen      uint64
	graphHit    *cachedGraph
	resolverHit struct {
		ver dbState
		fn  Resolver
	}
	// statsHit is what Stats read at some state of the database, week and limits; statsReads counts those reads.
	statsHit struct {
		ver  dbState
		lim  StatsLimits
		week string
		st   Stats
		ok   bool
	}
	statsReads atomic.Int64
	pagesHit   struct {
		ver   dbState
		pages []Info
	}
	kept sayings
}

// New returns a Store; idx may be nil, then nothing is indexed for search.
func New(sqldb *sql.DB, idx Indexer) *Store {
	return &Store{db: sqldb, idx: idx, Areas: AreasEN, now: time.Now}
}

// SetTaskIndexer makes every write and removal of a task page update the tasks' index in the same transaction.
func (s *Store) SetTaskIndexer(x TaskIndexer) { s.tasks = x }

func (s *Store) stamp() string { return s.now().UTC().Format("2006-01-02T15:04:05.000Z") }

const infoCols = "path, title, kind, rev, created, updated, by"

type scanner interface{ Scan(...any) error }

func scanInfo(r scanner, extra ...any) (Info, error) {
	var i Info
	var kind sql.NullString
	err := r.Scan(append([]any{&i.Path, &i.Title, &kind, &i.Rev, &i.Created, &i.Updated, &i.By}, extra...)...)
	i.Kind = Kind(kind.String)
	return i, err
}

// Get returns a live page, nil when there is none.
func (s *Store) Get(ctx context.Context, path string) (*Doc, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	var d Doc
	d.Info, err = scanInfo(s.db.QueryRowContext(ctx,
		"select "+infoCols+", body from docs where path = ? and deleted = 0", p), &d.Body)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// AuthorsOf is who wrote the live revision of each of the pages, in one query; a path with no live page is left out.
func (s *Store) AuthorsOf(ctx context.Context, paths []string) (map[string]string, error) {
	out := map[string]string{}
	if len(paths) == 0 {
		return out, nil
	}
	args := make([]any, len(paths))
	for i, p := range paths {
		args[i] = p
	}
	rows, err := s.db.QueryContext(ctx, "select path, by from docs where deleted = 0 and path in (?"+strings.Repeat(",?", len(paths)-1)+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p, by string
		if err := rows.Scan(&p, &by); err != nil {
			return nil, err
		}
		out[p] = by
	}
	return out, rows.Err()
}

// ListOpts narrows List.
type ListOpts struct {
	// Tasks includes the task pages (they are also included when Kind is episode, which task logs are).
	Tasks bool
	// Limit is 1000 when zero.
	Limit int
	// Kind lists the pages of that kind only, when set.
	Kind Kind
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func likePrefix(prefix string) string { return likeEscaper.Replace(prefix) + "%" }

// List returns the live pages under a folder (all of them for ""), newest first.
func (s *Store) List(ctx context.Context, prefix string, opts ListOpts) ([]Info, error) {
	q := "select " + infoCols + ` from docs where deleted = 0 and path like ? escape '\'`
	args := []any{likePrefix(prefix)}
	if !opts.Tasks && opts.Kind != KindEpisode {
		q += " and path not like 'tasks/%'"
	}
	if opts.Kind != "" {
		q += " and kind = ?"
		args = append(args, string(opts.Kind))
	}
	limit := opts.Limit
	if limit == 0 {
		limit = 1000
	}
	rows, err := s.db.QueryContext(ctx, q+" order by updated desc, path limit ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Info
	for rows.Next() {
		i, err := scanInfo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// Write writes a page, whatever it replaces. A page that does not say its kind keeps the one it had, else takes its
// folder's: the body written carries it.
func (s *Store) Write(ctx context.Context, path, body, by string) (*Doc, error) {
	return s.write(ctx, path, body, by, -1, OpWrite)
}

// SetStamps gives a live page the created and updated dates and the author an export held for it (an import writes the
// page first, which dates it now). An empty value is left as it is; a date is RFC 3339 and is stored the way stamp does.
// The page's current revision row follows, so the history does not contradict the page. Nothing else changes.
func (s *Store) SetStamps(ctx context.Context, path, created, updated, by string) error {
	p, err := CleanPath(path)
	if err != nil {
		return err
	}
	norm := func(v string) (string, error) {
		if v == "" {
			return "", nil
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return "", fmt.Errorf("date %q is not RFC 3339", v)
		}
		return t.UTC().Format("2006-01-02T15:04:05.000Z"), nil
	}
	c, err := norm(created)
	if err != nil {
		return err
	}
	u, err := norm(updated)
	if err != nil {
		return err
	}
	if c != "" && u != "" && c > u {
		return fmt.Errorf("%s: created %s is after updated %s", p, c, u)
	}
	// stored dates have one fixed width, so they compare as text
	if limit := s.now().UTC().Add(24 * time.Hour).Format("2006-01-02T15:04:05.000Z"); c > limit || u > limit {
		return fmt.Errorf("%s: a date is more than a day in the future", p)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `update docs set created = coalesce(nullif(?, ''), created), updated = coalesce(nullif(?, ''), updated),
		by = coalesce(nullif(?, ''), by) where path = ? and deleted = 0`, c, u, by, p)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%s: no such page", p)
	}
	if FromTheWeb(p) {
		by = "" // its lines have more than one author, which the export does not hold: they stay the importer's
	}
	if _, err := tx.ExecContext(ctx, `update revisions set at = coalesce(nullif(?, ''), at), by = coalesce(nullif(?, ''), by)
		where path = ? and rev = (select rev from docs where path = ?)`, u, by, p, p); err != nil {
		return err
	}
	if err := bumpEpoch(ctx, tx); err != nil { // the time of a revision moved: a snapshot of the past is stale
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.graphChanged() // LivePages caches created, updated and by
	return nil
}

// WriteAt is Write refusing (ErrChanged) to overwrite a page newer than base, the revision the writer read (0 for a
// page the writer saw absent).
func (s *Store) WriteAt(ctx context.Context, path, body, by string, base int) (*Doc, error) {
	return s.write(ctx, path, body, by, base, OpWrite)
}

func (s *Store) write(ctx context.Context, path, given, by string, base int, op Op) (*Doc, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	now := s.stamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var curRev, curDeleted int
	var curCreated, curBody string
	var curKind sql.NullString
	found := true
	err = tx.QueryRowContext(ctx, "select rev, created, deleted, kind, body from docs where path = ?", p).
		Scan(&curRev, &curCreated, &curDeleted, &curKind, &curBody)
	if err == sql.ErrNoRows {
		found = false
	} else if err != nil {
		return nil, err
	}
	if base >= 0 {
		seen := curRev
		if curDeleted != 0 {
			seen = 0
		}
		if seen != base {
			return nil, fmt.Errorf("%s %w (now rev %d): read it again", p, ErrChanged, curRev)
		}
	}
	rev := curRev + 1
	created := now
	if found {
		created = curCreated
	}
	task := isTaskPage(p)
	// a task page is of kind task: the task book writes its front matter, so none is added here
	taskID := taskIDRe.MatchString(p)
	var was *KindIs
	if found && curDeleted == 0 && IsKind(curKind.String) && Kind(curKind.String) != KindTask {
		was = &KindIs{Kind(curKind.String), FrontMatter(curBody)["is"]}
	}
	body := given
	var kind sql.NullString
	if !task {
		var k KindIs
		k, body = WithKind(p, given, s.Areas, was)
		kind = sql.NullString{String: string(k.Kind), Valid: true}
	}
	if taskID {
		kind = sql.NullString{String: string(KindTask), Valid: true}
	}
	title := TitleOf(p, body)

	if _, err := tx.ExecContext(ctx,
		`insert into docs (path, title, body, rev, created, updated, by, deleted, kind) values (?, ?, ?, ?, ?, ?, ?, 0, ?)
		on conflict (path) do update set title = excluded.title, body = excluded.body, rev = excluded.rev,
		updated = excluded.updated, by = excluded.by, deleted = 0, kind = excluded.kind`,
		p, title, body, rev, created, now, by, kind); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "insert into revisions (path, rev, at, by, op, body) values (?, ?, ?, ?, ?, ?)",
		p, rev, now, by, string(op), body); err != nil {
		return nil, err
	}
	if err := setLinks(ctx, tx, p, body); err != nil {
		return nil, err
	}
	if taskID && s.tasks != nil {
		if err := s.tasks.IndexTask(ctx, tx, p, body); err != nil {
			return nil, err
		}
	}
	// tasks are found by their own query, not by the search index
	if !task && s.idx != nil {
		if err := s.idx.IndexPage(ctx, tx, p, title, indexedBody(body)); err != nil {
			return nil, err
		}
	}
	err = tx.Commit()
	s.graphChanged()
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, p)
}

// Remove deletes a page as a revision: it leaves every list and search, its history stays.
func (s *Store) Remove(ctx context.Context, path, by string) error {
	p, err := CleanPath(path)
	if err != nil {
		return err
	}
	now := s.stamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rev int
	err = tx.QueryRowContext(ctx, "select rev from docs where path = ? and deleted = 0", p).Scan(&rev)
	if err == sql.ErrNoRows {
		return fmt.Errorf("no document %s", p)
	}
	if err != nil {
		return err
	}
	for _, st := range []struct {
		q    string
		args []any
	}{
		{"update docs set deleted = 1, rev = ?, updated = ?, by = ? where path = ?", []any{rev + 1, now, by, p}},
		{"insert into revisions (path, rev, at, by, op, body) values (?, ?, ?, ?, 'delete', '')", []any{p, rev + 1, now, by}},
		{"delete from links where src = ?", []any{p}},
	} {
		if _, err := tx.ExecContext(ctx, st.q, st.args...); err != nil {
			return err
		}
	}
	if (!strings.HasPrefix(p, "tasks/") || isLogPath(p)) && s.idx != nil {
		if err := s.idx.RemovePage(ctx, tx, p); err != nil {
			return err
		}
	}
	if taskIDRe.MatchString(p) && s.tasks != nil {
		if err := s.tasks.DropTask(ctx, tx, p); err != nil {
			return err
		}
	}
	err = tx.Commit()
	s.graphChanged()
	return err
}

// RevisionsBy counts the revisions an author wrote at or after since (a delete leaves one too). It reads revisions_at,
// so it stays cheap however many revisions there are.
func (s *Store) RevisionsBy(ctx context.Context, by string, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "select count(*) from revisions where by = ? and at >= ?", by,
		since.UTC().Format("2006-01-02T15:04:05.000Z")).Scan(&n)
	return n, err
}

// PathsBy lists the pages an author changed at or after since, each once, the latest change first.
func (s *Store) PathsBy(ctx context.Context, by string, since time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, // the index is named: to group by path SQLite would take the path's, and read every revision there is
		"select path from revisions indexed by revisions_at where by = ? and at >= ? group by path order by max(at) desc", by,
		since.UTC().Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// History returns a page's revisions, newest first.
func (s *Store) History(ctx context.Context, path string) ([]HistoryEntry, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "select path, rev, at, by, op from revisions where path = ? order by rev desc", p)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryEntry
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.Path, &h.Rev, &h.At, &h.By, &h.Op); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Revision returns one version of a page, nil when there is none.
func (s *Store) Revision(ctx context.Context, path string, rev int) (*Revision, error) {
	p, err := CleanPath(path)
	if err != nil {
		return nil, err
	}
	var r Revision
	err = s.db.QueryRowContext(ctx, "select path, rev, at, by, op, body from revisions where path = ? and rev = ?", p, rev).
		Scan(&r.Path, &r.Rev, &r.At, &r.By, &r.Op, &r.Body)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &r, err
}

// Restore puts an older version back, as a new revision on top.
func (s *Store) Restore(ctx context.Context, path string, rev int, by string) (*Doc, error) {
	r, err := s.Revision(ctx, path, rev)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Op == OpDelete {
		return nil, fmt.Errorf("no version %d of %s to restore", rev, path)
	}
	return s.write(ctx, path, r.Body, by, -1, OpRestore)
}

// Resolver returns a resolver over the live pages, from one query: build it once per request, not per link. It is
// kept until a write changes the pages (the version is read before the query, so a racing write leaves it stale).
func (s *Store) Resolver(ctx context.Context) (Resolver, error) {
	ver := s.graphStamp(ctx)
	s.graphMu.Lock()
	hit := s.resolverHit
	s.graphMu.Unlock()
	if hit.fn != nil && hit.ver == ver {
		return hit.fn, nil
	}
	fn, err := s.resolver(ctx)
	if err != nil {
		return nil, err
	}
	s.graphMu.Lock()
	s.resolverHit.ver, s.resolverHit.fn = ver, fn
	s.graphMu.Unlock()
	return fn, nil
}

// LivePages is every live page outside the tasks (List with no limit), kept until a write changes the pages, as the
// resolver is: a write, a move or a removal reads it again. Callers only read the slice.
func (s *Store) LivePages(ctx context.Context) ([]Info, error) {
	ver := s.graphStamp(ctx)
	s.graphMu.Lock()
	hit := s.pagesHit
	s.graphMu.Unlock()
	if hit.pages != nil && hit.ver == ver {
		return hit.pages, nil
	}
	pages, err := s.List(ctx, "", ListOpts{Limit: 1_000_000})
	if err != nil {
		return nil, err
	}
	if pages == nil {
		pages = []Info{}
	}
	akas, err := s.akas(ctx)
	if err != nil {
		return nil, err
	}
	for i := range pages {
		pages[i].Aka = akas[pages[i].Path]
	}
	s.graphMu.Lock()
	s.pagesHit.ver, s.pagesHit.pages = ver, pages
	s.graphMu.Unlock()
	return pages, nil
}

// akas is the aka of every live page that declares one.
func (s *Store) akas(ctx context.Context) (map[string][]string, error) {
	pages, _, err := s.sayings(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for p, x := range pages {
		if len(x.aka) > 0 {
			out[p] = x.aka
		}
	}
	return out, nil
}

func (s *Store) resolver(ctx context.Context) (Resolver, error) {
	rows, err := s.db.QueryContext(ctx, "select path, title from docs where deleted = 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	titles := map[string]string{}
	for rows.Next() {
		var p, title string
		if err := rows.Scan(&p, &title); err != nil {
			return nil, err
		}
		paths = append(paths, p)
		// a task is linked by its id; a web chat's page answers to its file name only, never to a title of the owner's
		if !strings.HasPrefix(p, "tasks/") && !FromTheWeb(p) {
			titles[p] = title
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	akas, err := s.akas(ctx)
	if err != nil {
		return nil, err
	}
	return orByTitle(MakeAkaResolver(paths, akas), titles), nil
}

var webPage = regexp.MustCompile(`^web/.+\.web(-\d+)?\.md$`)

// FromTheWeb is whether a page is one a web chat wrote on, up to 1.15.0 (web/people/bob.web.md), not one of a folder web/ of the owner's.
func FromTheWeb(p string) bool { return webPage.MatchString(p) }

// orByTitle is a resolver that, where r finds nothing, takes a plain name (no "/") as a page's title, whatever its case.
// People, clients and places have names with spaces and accents, their files have not: without it, what an assistant
// writes («about [[Two Moons Brewery]]») leads nowhere. A title that two pages share resolves to none, as an aka does.
func orByTitle(r Resolver, titles map[string]string) Resolver {
	byTitle := map[string]string{}
	for p, title := range titles {
		k := strings.ToLower(strings.TrimSpace(title))
		if _, dup := byTitle[k]; dup {
			byTitle[k] = ""
		} else {
			byTitle[k] = p
		}
	}
	return func(target string) string {
		if p := r(target); p != "" || strings.Contains(target, "/") {
			return p
		}
		return byTitle[strings.ToLower(strings.TrimSpace(stripMD(target)))]
	}
}

// Link is an outgoing link: its target as written, the path it resolves to ("" if none) and its relation ("" if plain).
type Link struct {
	Target string
	Path   string
	Rel    string
}

// Related is a page that names its relation to another.
type Related struct {
	From string
	Rel  string
}

// Links are a page's links both ways.
type Links struct {
	Out []Link
	// Back are the pages that link here, sorted.
	Back    []string
	Related []Related
}

// Links returns a page's links both ways, resolved to paths where they exist. A nil resolver is built from the
// database.
func (s *Store) Links(ctx context.Context, path string, resolve Resolver) (Links, error) {
	var res Links
	p, err := CleanPath(path)
	if err != nil {
		return res, err
	}
	if resolve == nil {
		if resolve, err = s.Resolver(ctx); err != nil {
			return res, err
		}
	}
	rows, err := s.db.QueryContext(ctx, "select dst, rel from links where src = ? order by rel = '', rel, dst", p)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.Target, &l.Rel); err != nil {
			rows.Close()
			return res, err
		}
		l.Path = resolve(l.Target)
		res.Out = append(res.Out, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	// a link reaches this page when it names it (by path, by name, by an aka or by its title) and resolves to it
	var title, body string
	if err := s.db.QueryRowContext(ctx, "select title, body from docs where path = ? and deleted = 0", p).Scan(&title, &body); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return res, err
	}
	name := strings.ToLower(lastSegment(strings.TrimSuffix(p, ".md")))
	query, args := `select src, dst, rel from links where lower(dst) in (?, ?) or dst = ? or lower(dst) like ? escape '\'`,
		[]any{name, strings.ToLower(title), title, "%/" + likeEscaper.Replace(name)}
	if len(Aka(body)) > 0 {
		// SQLite folds ASCII only, so with an aka every plain-name link is a candidate and resolve() decides
		query += ` or dst not like '%/%'`
	}
	cands, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return res, err
	}
	defer cands.Close()
	back := map[string]bool{}
	for cands.Next() {
		var src, dst, rel string
		if err := cands.Scan(&src, &dst, &rel); err != nil {
			return res, err
		}
		if src == p || resolve(dst) != p {
			continue
		}
		back[src] = true
		if rel != "" {
			res.Related = append(res.Related, Related{From: src, Rel: rel})
		}
	}
	for src := range back {
		res.Back = append(res.Back, src)
	}
	sort.Strings(res.Back)
	return res, cands.Err()
}

// setLinks replaces a page's edges in `links`: its relations with their name, its other links with none.
func setLinks(ctx context.Context, tx *sql.Tx, path, body string) error {
	if _, err := tx.ExecContext(ctx, "delete from links where src = ?", path); err != nil {
		return err
	}
	for _, e := range EdgesOf(body) {
		if _, err := tx.ExecContext(ctx, "insert or ignore into links (src, dst, rel) values (?, ?, ?)",
			path, e.Target, e.Rel); err != nil {
			return err
		}
	}
	return nil
}
