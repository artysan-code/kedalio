package memory

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"sync"

	"kedalio/core/db"
)

// headSteps is an index that holds what the lists of pages read. In `docs` every column but the path and the title stands
// after the text, so a list of kinds or dates read (and deciphered) every text of the memory. Its own migration name:
// the release before still starts on the database.
var headSteps = []string{
	`create index docs_heads on docs (path, title, kind, rev, created, updated, by) where deleted = 0;`,
}

func migrateHeads(ctx context.Context, sqldb *sql.DB) error {
	return db.Migrate(ctx, sqldb, "memory_heads", headSteps)
}

// said is what the recall graph needs from the text of a page, besides its links.
type said struct {
	aka []string
	// parents are the targets of «pagina madre → [[x]]».
	parents []string
	// noted are the named relations whose line has a note: the ones that may have ended.
	noted []Edge
	// week is the page a diary day was summed up in (front matter `summarised`).
	week string
}

// mayHoldSaid is a text that may say one of those, as SQL: nearly every page says none and is not brought here.
const mayHoldSaid = `(body like '---%' and instr(body, char(10) || 'aka:') > 0 or body like '%madre%' or body like '%padre%'
	or body like '%parent%' or body like '%fino al%' or body like '%until%' or body like '%summarised:%')`

func saidOf(body string) said {
	s := said{aka: Aka(body), week: FrontMatter(body)["summarised"]}
	for _, m := range parentRe.FindAllStringSubmatch(body, -1) {
		s.parents = append(s.parents, m[1])
	}
	for _, e := range EdgesOf(body) {
		if e.Rel != "" && e.Note != "" {
			s.noted = append(s.noted, e)
		}
	}
	return s
}

func (s said) nothing() bool {
	return len(s.aka) == 0 && len(s.parents) == 0 && len(s.noted) == 0 && s.week == ""
}

// sayings are the pages that say something, kept between two readings: after a write only the pages written since are
// read again, not every text. row and epoch say how far they go: the last row of `revisions`, where each write, move,
// removal and restore adds one whichever process makes it, and the epoch, moved by what changes a page and adds none.
type sayings struct {
	mu         sync.Mutex
	full       bool
	row, epoch int64
	pages      map[string]said
	paths      []string // sorted
}

// sayings is what the live pages say now. Callers only read it: a change makes a new map.
func (s *Store) sayings(ctx context.Context) (map[string]said, []string, error) {
	k := &s.kept
	k.mu.Lock()
	defer k.mu.Unlock()
	var row, epoch int64
	// read before the pages: a write that lands in between is read twice, never missed
	if err := s.db.QueryRowContext(ctx, `select coalesce((select max(rowid) from revisions), 0),
		(select n from asof_epoch where id = 1)`).Scan(&row, &epoch); err != nil {
		return nil, nil, err
	}
	if k.full && row == k.row && epoch == k.epoch {
		return k.pages, k.paths, nil
	}
	pages := map[string]said{}
	query, args := "select path, body from docs where deleted = 0 and "+mayHoldSaid, []any{}
	if k.full && row > k.row && epoch == k.epoch {
		pages = maps.Clone(k.pages)
		query = `select w.path, coalesce(d.body, '') from (select distinct path from revisions not indexed where rowid > ?) w
			left join docs d on d.path = w.path and d.deleted = 0`
		args = append(args, k.row)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var path, body string
		if err := rows.Scan(&path, &body); err != nil {
			return nil, nil, err
		}
		if x := saidOf(body); x.nothing() {
			delete(pages, path)
		} else {
			pages[path] = x
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	k.full, k.row, k.epoch, k.pages, k.paths = true, row, epoch, pages, slices.Sorted(maps.Keys(pages))
	return k.pages, k.paths, nil
}
