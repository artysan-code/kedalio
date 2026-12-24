package memory

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// BrokenLink is a page that links to a page that does not exist.
type BrokenLink struct{ Page, Link string }

// LongPage is a page over the length its area allows.
type LongPage struct {
	Page  string
	Words int
	// Kind is the page's kind, "" when it has none.
	Kind Kind
}

// Health is the memory against its rules: what memory_list what=health answers.
type Health struct {
	Pages       int
	Orphans     []string
	BrokenLinks []BrokenLink
	TooLong     []LongPage
	// Secrets are the live pages, tasks included, whose text looks secret: paths only, never the text. SecretKinds
	// says why, by path, in the words of the function Health was given (a jwt, name = value: DB_PASSWORD), never with
	// the value. Nil when Health was not asked. The older versions are SecretRevisions's, a scan of its own.
	Secrets     []string
	SecretKinds map[string][]string
}

var healthWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

// Health reads every live page once: the pages nothing links to (the self page, the diary, the inbox and the views are
// entry points, not orphans), the links that lead nowhere (the diary is append-only: a link it made to a page since
// removed is history, not a fault), and the pages over maxWords(area). Tasks are not pages of the brain here.
// With secret set it also reads every live page, tasks too, for what secret says is one: a secret written before a
// check refused it is still there, and only the owner decides what to do about it. Health looks at live pages only: it
// runs often, and the revisions are many; SecretRevisions reads them.
// secret answers why a text looks secret, nothing when it does not; it reads the stored text, not an answer's mask.
func (s *Store) Health(ctx context.Context, areas Areas, maxWords func(area string) int, secret func(string) []string) (Health, error) {
	var h Health
	if secret != nil {
		var err error
		if h.Secrets, h.SecretKinds, err = s.secrets(ctx, secret); err != nil {
			return h, err
		}
	}
	pages, orphans, broken, err := s.Graph(ctx, areas)
	if err != nil {
		return h, err
	}
	h.Pages, h.Orphans, h.BrokenLinks, h.TooLong = len(pages), orphans, broken, []LongPage{}
	rows, err := s.db.QueryContext(ctx, "select path, body, coalesce(kind, '') from docs where deleted = 0 and path not like 'tasks/%' order by path")
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for rows.Next() {
		var path, body string
		var kind Kind
		if err := rows.Scan(&path, &body, &kind); err != nil {
			return h, err
		}
		if n := pageWords(body); n > maxWords(strings.SplitN(path, "/", 2)[0]) {
			h.TooLong = append(h.TooLong, LongPage{path, n, kind})
		}
	}
	return h, rows.Err()
}

// Graph reads the live pages' paths and the link table, no page text: the pages (tasks left out), the ones nothing
// links to (the self page, the diary, the inbox and the views are entry points, not orphans) and the links that lead
// nowhere (the diary is append-only: a link it made to a page since removed is history, not a fault).
func (s *Store) Graph(ctx context.Context, areas Areas) (pages []string, orphans []string, broken []BrokenLink, err error) {
	resolve, err := s.Resolver(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, "select path from docs where deleted = 0 and path not like 'tasks/%' order by path")
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		pages = append(pages, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	out := map[string][]string{}
	links, err := s.db.QueryContext(ctx, "select distinct src, dst from links where src not like 'tasks/%' order by src, dst")
	if err != nil {
		return nil, nil, nil, err
	}
	for links.Next() {
		var src, dst string
		if err := links.Scan(&src, &dst); err != nil {
			links.Close()
			return nil, nil, nil, err
		}
		out[src] = append(out[src], dst)
	}
	links.Close()
	if err := links.Err(); err != nil {
		return nil, nil, nil, err
	}
	linked := map[string]bool{}
	orphans, broken = []string{}, []BrokenLink{}
	for _, p := range pages {
		area := strings.SplitN(p, "/", 2)[0]
		for _, target := range out[p] {
			if to := resolve(target); to != "" {
				linked[to] = true
			} else if area != areas.Diary {
				broken = append(broken, BrokenLink{p, target})
			}
		}
	}
	for _, p := range pages {
		switch area := strings.SplitN(p, "/", 2)[0]; area {
		case "views", areas.Self, areas.Diary, areas.Inbox:
		default:
			// what a web chat said stands by itself, with at most a link to the page it goes with
			if !linked[p] && !(area == "web" && strings.Contains(p, ".web")) {
				orphans = append(orphans, p)
			}
		}
	}
	return pages, orphans, broken, nil
}

// secrets is the live pages whose stored body secret flags, in path order, with its reasons.
func (s *Store) secrets(ctx context.Context, secret func(string) []string) (live []string, why map[string][]string, err error) {
	live, why = []string{}, map[string][]string{}
	rows, err := s.db.QueryContext(ctx, "select path, body from docs where deleted = 0 order by path")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var path, body string
		if err := rows.Scan(&path, &body); err != nil {
			return nil, nil, err
		}
		if k := secret(body); len(k) > 0 {
			live, why[path] = append(live, path), k
		}
	}
	return live, why, rows.Err()
}

// SecretRevisions is the older versions whose stored body secret flags («path@rev», in path and revision order), with
// its reasons by the same name: paths only, never the text. The live version is not here, it is Health's. It reads
// every revision, so it is a command of its own, not part of Health.
func (s *Store) SecretRevisions(ctx context.Context, secret func(string) []string) (older []string, why map[string][]string, err error) {
	older, why = []string{}, map[string][]string{}
	// the live version is in revisions too, as the newest: it is the page's, already counted by Health
	revs, err := s.db.QueryContext(ctx, `select r.path, r.rev, r.body from revisions r
		left join docs d on d.path = r.path and d.rev = r.rev and d.deleted = 0
		where d.path is null and r.body != '' order by r.path, r.rev`)
	if err != nil {
		return nil, nil, err
	}
	defer revs.Close()
	for revs.Next() {
		var path, body string
		var rev int
		if err := revs.Scan(&path, &rev, &body); err != nil {
			return nil, nil, err
		}
		if k := secret(body); len(k) > 0 {
			at := path + "@" + strconv.Itoa(rev)
			older, why[at] = append(older, at), k
		}
	}
	return older, why, revs.Err()
}
